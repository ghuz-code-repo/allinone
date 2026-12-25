package service

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ---------- "My house": information about a particular house ----------

type HouseInfo struct {
	ID        int64     `json:"id" db:"id"`
	HouseID   *int64    `json:"houseId" db:"house_id"` // nil = every house
	Icon      string    `json:"icon" db:"icon"`
	TitleUz   string    `json:"titleUz" db:"title_uz"`
	TitleRu   string    `json:"titleRu" db:"title_ru"`
	BodyUz    string    `json:"bodyUz" db:"body_uz"`
	BodyRu    string    `json:"bodyRu" db:"body_ru"`
	Sort      int       `json:"sort" db:"sort"`
	Active    bool      `json:"active" db:"active"`
	UpdatedAt time.Time `json:"updatedAt" db:"updated_at"`
	Media     []Media   `json:"media" db:"-"`
}

// withMedia fills in the attached files of the sections.
func (s *Service) withMedia(ctx context.Context, list []HouseInfo) ([]HouseInfo, error) {
	ids := make([]int64, len(list))
	for i := range list {
		ids[i] = list[i].ID
	}
	media, err := s.mediaOf(ctx, MediaHouseInfo, ids)
	if err != nil {
		return nil, err
	}
	for i := range list {
		list[i].Media = media[list[i].ID]
		if list[i].Media == nil {
			list[i].Media = []Media{}
		}
	}
	return list, nil
}

const houseInfoSelect = `SELECT id, house_id, icon, title_uz, title_ru, body_uz, body_ru, sort, active, updated_at FROM house_info`

// HouseInfoAdmin lists sections of one house (houseID > 0) or the ones shown in every house (houseID = 0).
func (s *Service) HouseInfoAdmin(ctx context.Context, houseID int64) ([]HouseInfo, error) {
	rows, _ := s.db.Query(ctx, houseInfoSelect+` WHERE house_id IS NOT DISTINCT FROM NULLIF($1, 0) ORDER BY sort, id`, houseID)
	list, err := pgx.CollectRows(rows, pgx.RowToStructByName[HouseInfo])
	if err != nil {
		return nil, err
	}
	return s.withMedia(ctx, list)
}

type HouseInfoInput struct {
	HouseID int64  `json:"houseId"` // 0 = every house
	Icon    string `json:"icon"`
	TitleUz string `json:"titleUz"`
	TitleRu string `json:"titleRu"`
	BodyUz  string `json:"bodyUz"`
	BodyRu  string `json:"bodyRu"`
	Sort    int    `json:"sort"`
	Active  bool   `json:"active"`
}

func (in *HouseInfoInput) validate() error {
	in.TitleUz, in.TitleRu = strings.TrimSpace(in.TitleUz), strings.TrimSpace(in.TitleRu)
	in.BodyUz, in.BodyRu = strings.TrimSpace(in.BodyUz), strings.TrimSpace(in.BodyRu)
	in.Icon = strings.TrimSpace(in.Icon)
	if in.TitleRu == "" || in.TitleUz == "" {
		return invalid("Укажите заголовок на русском и узбекском")
	}
	if in.BodyRu == "" && in.BodyUz == "" {
		return invalid("Напишите текст раздела")
	}
	if in.BodyRu == "" || in.BodyUz == "" {
		return invalid("Напишите текст на обоих языках: житель видит раздел на своём языке")
	}
	if utf8.RuneCountInString(in.BodyRu) > 4000 || utf8.RuneCountInString(in.BodyUz) > 4000 {
		return invalid("Текст раздела — не длиннее 4000 символов")
	}
	if in.Icon == "" {
		in.Icon = "ℹ️"
	}
	if utf8.RuneCountInString(in.Icon) > 4 {
		return invalid("Значок — один эмодзи")
	}
	return nil
}

func (s *Service) CreateHouseInfo(ctx context.Context, actor Actor, in HouseInfoInput) (int64, error) {
	if err := in.validate(); err != nil {
		return 0, err
	}
	if in.HouseID > 0 {
		var ok bool
		if err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM houses WHERE id = $1)`, in.HouseID).Scan(&ok); err != nil {
			return 0, err
		}
		if !ok {
			return 0, invalid("Дом не найден")
		}
	}
	var id int64
	err := s.db.QueryRow(ctx, `INSERT INTO house_info (house_id, icon, title_uz, title_ru, body_uz, body_ru, sort, active, updated_by)
		VALUES (NULLIF($1, 0), $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id`,
		in.HouseID, in.Icon, in.TitleUz, in.TitleRu, in.BodyUz, in.BodyRu, in.Sort, in.Active, actor.ID).Scan(&id)
	return id, err
}

func (s *Service) UpdateHouseInfo(ctx context.Context, actor Actor, id int64, in HouseInfoInput) error {
	if err := in.validate(); err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `UPDATE house_info SET icon = $2, title_uz = $3, title_ru = $4, body_uz = $5, body_ru = $6,
		sort = $7, active = $8, updated_at = now(), updated_by = $9 WHERE id = $1`,
		id, in.Icon, in.TitleUz, in.TitleRu, in.BodyUz, in.BodyRu, in.Sort, in.Active, actor.ID)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *Service) DeleteHouseInfo(ctx context.Context, id int64) error {
	rows, _ := s.db.Query(ctx, `SELECT id::text FROM content_media WHERE house_info_id = $1`, id)
	files, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM house_info WHERE id = $1`, id) // media rows go with it
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if err == nil {
		s.removeMediaFiles(files)
	}
	return err
}

// MyHouse is what a resident sees about one of their houses.
type MyHouse struct {
	ID       int64       `json:"id"`
	Name     string      `json:"name"`
	Address  string      `json:"address"`
	Sections []HouseInfo `json:"sections"`
}

// ResidentHouses returns the houses of the resident's confirmed premises with their information.
// Sections may contain entry codes and staff phones, so unconfirmed links do not see them.
func (s *Service) ResidentHouses(ctx context.Context, residentID int64) ([]MyHouse, error) {
	rows, _ := s.db.Query(ctx, `
		SELECT DISTINCT h.id, h.name, concat_ws(', ', NULLIF(h.city, ''), NULLIF(h.street, ''), NULLIF(h.building, '')) AS address
		FROM resident_premises rp JOIN premises p ON p.id = rp.premise_id JOIN houses h ON h.id = p.house_id
		WHERE rp.tg_user_id = $1 AND rp.verified ORDER BY h.name`, residentID)
	type row struct {
		ID      int64  `db:"id"`
		Name    string `db:"name"`
		Address string `db:"address"`
	}
	houses, err := pgx.CollectRows(rows, pgx.RowToStructByName[row])
	if err != nil {
		return nil, err
	}
	out := make([]MyHouse, 0, len(houses))
	for _, h := range houses {
		// sections of this house first, then the ones shown in every house, each group in its own order
		rows, _ := s.db.Query(ctx, houseInfoSelect+` WHERE active AND (house_id = $1 OR house_id IS NULL)
			ORDER BY house_id IS NULL, sort, id`, h.ID)
		sections, err := pgx.CollectRows(rows, pgx.RowToStructByName[HouseInfo])
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		if sections, err = s.withMedia(ctx, sections); err != nil {
			return nil, err
		}
		out = append(out, MyHouse{ID: h.ID, Name: h.Name, Address: h.Address, Sections: sections})
	}
	return out, nil
}

type HouseAddress struct {
	ID       int64   `json:"id" db:"id"`
	Name     string  `json:"name" db:"name"`
	City     *string `json:"city" db:"city"`
	Street   *string `json:"street" db:"street"`
	Building *string `json:"building" db:"building"`
}

func (s *Service) HouseAddresses(ctx context.Context) ([]HouseAddress, error) {
	rows, _ := s.db.Query(ctx, `SELECT id, name, city, street, building FROM houses ORDER BY name`)
	return pgx.CollectRows(rows, pgx.RowToStructByName[HouseAddress])
}

// SetHouseAddress edits the address residents see at the top of "My house" and, unless name is nil, the name of
// the house. Everything refers to a house by its id, so a new name shows at once in requests, reports and the bot;
// only the registry import finds houses by name and needs the new one in the "house" column.
func (s *Service) SetHouseAddress(ctx context.Context, id int64, name *string, city, street, building string) error {
	if name != nil {
		n := strings.Join(strings.Fields(*name), " ")
		if n == "" {
			return invalid("Укажите название дома")
		}
		if utf8.RuneCountInString(n) > 120 {
			return invalid("Название дома — не длиннее 120 символов")
		}
		name = &n
	}
	tag, err := s.db.Exec(ctx, `UPDATE houses SET name = COALESCE($5, name), city = NULLIF($2, ''), street = NULLIF($3, ''),
		building = NULLIF($4, '') WHERE id = $1`,
		id, strings.TrimSpace(city), strings.TrimSpace(street), strings.TrimSpace(building), name)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return invalid("Дом с таким названием уже есть")
	}
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}
