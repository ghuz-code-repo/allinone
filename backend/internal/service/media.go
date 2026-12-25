package service

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// ---------- media of FAQ answers and "My house" sections ----------

// Media is a photo, video or PDF attached to a FAQ answer or a "My house" section.
type Media struct {
	ID   string `json:"id" db:"id"`
	Mime string `json:"mime" db:"mime"`
	Name string `json:"name" db:"name"`
	Size int64  `json:"size" db:"size"`
}

// Media owners: the column that links a file to its owner.
const (
	MediaFAQ       = "faq"
	MediaHouseInfo = "house_info"
)

var mediaColumn = map[string]string{MediaFAQ: "faq_id", MediaHouseInfo: "house_info_id"}

const maxMediaPerItem = 10

// mediaLimits: allowed types and their maximum size. The type is detected from the content, not trusted from the browser.
var mediaLimits = map[string]int64{
	"image/jpeg":      15 << 20,
	"image/png":       15 << 20,
	"image/webp":      15 << 20,
	"image/gif":       15 << 20,
	"video/mp4":       50 << 20,
	"video/webm":      50 << 20,
	"video/quicktime": 50 << 20,
	"application/pdf": 20 << 20,
}

// MaxMediaBytes is the largest upload accepted at all (the biggest limit above).
const MaxMediaBytes = 50 << 20

// sniffMedia detects the file type from its first bytes.
func sniffMedia(head []byte) string {
	mime := http.DetectContentType(head)
	if i := strings.IndexByte(mime, ';'); i >= 0 {
		mime = mime[:i]
	}
	// MP4 family the standard sniffer does not know: QuickTime (.mov from iPhones) and other ISO brands.
	if mime == "application/octet-stream" && len(head) >= 12 && string(head[4:8]) == "ftyp" {
		if string(head[8:12]) == "qt  " {
			return "video/quicktime"
		}
		return "video/mp4"
	}
	return mime
}

func cleanMediaName(name string) string {
	name = strings.TrimSpace(filepath.Base(strings.ReplaceAll(name, "\\", "/")))
	if name == "." || name == "/" {
		name = ""
	}
	if utf8.RuneCountInString(name) > 120 {
		name = string([]rune(name)[:120])
	}
	return name
}

// AddMedia stores an uploaded file and attaches it to a FAQ answer or a "My house" section.
func (s *Service) AddMedia(ctx context.Context, owner string, ownerID int64, name string, data io.Reader) (Media, error) {
	col, ok := mediaColumn[owner]
	if !ok {
		return Media{}, invalid("Неизвестный раздел")
	}
	var exists bool
	var count int
	if err := s.db.QueryRow(ctx, fmt.Sprintf(`SELECT EXISTS(SELECT 1 FROM %s WHERE id = $1),
		(SELECT count(*) FROM content_media WHERE %s = $1)`, owner, col), ownerID).Scan(&exists, &count); err != nil {
		return Media{}, err
	}
	if !exists {
		return Media{}, ErrNotFound
	}
	if count >= maxMediaPerItem {
		return Media{}, invalid("Не больше %d файлов в одном разделе", maxMediaPerItem)
	}

	br := bufio.NewReaderSize(data, 512)
	head, _ := br.Peek(512)
	mime := sniffMedia(head)
	limit, ok := mediaLimits[mime]
	if !ok {
		return Media{}, invalid("Можно добавить фото (JPEG, PNG, WebP, GIF), видео (MP4, WebM, MOV) или PDF")
	}

	if err := os.MkdirAll(s.cfg.FilesDir, 0o755); err != nil {
		return Media{}, err
	}
	tmp, err := os.CreateTemp(s.cfg.FilesDir, "upload-*")
	if err != nil {
		return Media{}, err
	}
	defer os.Remove(tmp.Name()) // no-op after the rename
	size, err := io.Copy(tmp, io.LimitReader(br, limit+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return Media{}, err
	}
	if size > limit {
		kind := map[string]string{"image": "Фото", "video": "Видео", "application": "PDF"}[strings.Split(mime, "/")[0]]
		return Media{}, invalid("%s — не больше %d МБ", kind, limit>>20)
	}

	// a long upload may outlive the request deadline; the file is already here, so finish the job
	ctx = context.WithoutCancel(ctx)
	m := Media{Mime: mime, Name: cleanMediaName(name), Size: size}
	if err := s.db.QueryRow(ctx, fmt.Sprintf(`INSERT INTO content_media (%s, mime, name, size) VALUES ($1, $2, $3, $4) RETURNING id::text`, col),
		ownerID, m.Mime, m.Name, m.Size).Scan(&m.ID); err != nil {
		return Media{}, err
	}
	if err := os.Rename(tmp.Name(), s.FilePath(m.ID)); err != nil {
		_, _ = s.db.Exec(ctx, `DELETE FROM content_media WHERE id = $1::uuid`, m.ID)
		return Media{}, err
	}
	return m, nil
}

// DeleteMedia removes one attached file.
func (s *Service) DeleteMedia(ctx context.Context, id string) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM content_media WHERE id = $1::uuid`, id)
	if err != nil {
		return ErrNotFound // not a uuid
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	_ = os.Remove(s.FilePath(id))
	return nil
}

// removeMediaFiles deletes files on disk whose rows were removed together with their owner.
func (s *Service) removeMediaFiles(ids []string) {
	for _, id := range ids {
		_ = os.Remove(s.FilePath(id))
	}
}

// mediaOf loads the files of several owners at once, in upload order.
func (s *Service) mediaOf(ctx context.Context, owner string, ids []int64) (map[int64][]Media, error) {
	out := map[int64][]Media{}
	if len(ids) == 0 {
		return out, nil
	}
	col := mediaColumn[owner]
	rows, err := s.db.Query(ctx, fmt.Sprintf(`SELECT %s, id::text, mime, name, size FROM content_media
		WHERE %s = ANY($1) ORDER BY created_at, id`, col, col), ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var ownerID int64
		var m Media
		if err := rows.Scan(&ownerID, &m.ID, &m.Mime, &m.Name, &m.Size); err != nil {
			return nil, err
		}
		out[ownerID] = append(out[ownerID], m)
	}
	return out, rows.Err()
}

// MediaFile is what the file endpoint needs to serve an attached file.
type MediaFile struct {
	Mime string
	Name string
}

// MediaInfo returns the type and name of an attached file.
func (s *Service) MediaInfo(ctx context.Context, id string) (MediaFile, error) {
	var f MediaFile
	err := s.db.QueryRow(ctx, `SELECT mime, name FROM content_media WHERE id = $1::uuid`, id).Scan(&f.Mime, &f.Name)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return f, ErrNotFound
		}
		return f, ErrNotFound // malformed id
	}
	return f, nil
}

// CanResidentSeeMedia: FAQ files are open to every resident; "My house" files only to confirmed residents
// of that house (or of any house, for sections shown in every house). Hidden items are not served.
func (s *Service) CanResidentSeeMedia(ctx context.Context, residentID int64, id string) (bool, error) {
	var ok bool
	err := s.db.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM content_media m
			LEFT JOIN faq f ON f.id = m.faq_id
			LEFT JOIN house_info hi ON hi.id = m.house_info_id
			WHERE m.id = $2::uuid AND (
				f.active
				OR (hi.active AND EXISTS(
					SELECT 1 FROM resident_premises rp JOIN premises p ON p.id = rp.premise_id
					WHERE rp.tg_user_id = $1 AND rp.verified AND (hi.house_id IS NULL OR p.house_id = hi.house_id)))))`,
		residentID, id).Scan(&ok)
	return ok, err
}
