package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// ---------- Problem catalog ----------

type CatalogNode struct {
	ID                int64   `json:"id" db:"id"`
	ParentID          *int64  `json:"parentId" db:"parent_id"`
	TitleUz           string  `json:"titleUz" db:"title_uz"`
	TitleRu           string  `json:"titleRu" db:"title_ru"`
	HintUz            *string `json:"hintUz" db:"hint_uz"`
	HintRu            *string `json:"hintRu" db:"hint_ru"`
	UrgentQuestionUz  *string `json:"urgentQuestionUz" db:"urgent_question_uz"`
	UrgentQuestionRu  *string `json:"urgentQuestionRu" db:"urgent_question_ru"`
	EmergencyNoticeUz *string `json:"emergencyNoticeUz" db:"emergency_notice_uz"`
	EmergencyNoticeRu *string `json:"emergencyNoticeRu" db:"emergency_notice_ru"`
	Priority          string  `json:"priority" db:"priority"`
	RequiresPhoto     bool    `json:"requiresPhoto" db:"requires_photo"`
	Responsibility    string  `json:"responsibility" db:"responsibility"`
	SupplierContactUz *string `json:"supplierContactUz" db:"supplier_contact_uz"`
	SupplierContactRu *string `json:"supplierContactRu" db:"supplier_contact_ru"`
	ServiceID         *int64  `json:"serviceId" db:"service_id"`
	ServiceTitleUz    *string `json:"serviceTitleUz" db:"service_title_uz"`
	ServiceTitleRu    *string `json:"serviceTitleRu" db:"service_title_ru"`
	PriceType         *string `json:"priceType" db:"price_type"`
	Price             *int64  `json:"price" db:"price"`
	Unit              *string `json:"unit" db:"unit"`
	// settings visible to staff
	SlaReactMin    int     `json:"slaReactMin" db:"sla_react_min"`
	SlaResolveMin  int     `json:"slaResolveMin" db:"sla_resolve_min"`
	Specialization *string `json:"specialization" db:"specialization"`
	DurationMin    int     `json:"durationMin" db:"duration_min"`
	Sort           int     `json:"sort" db:"sort"`
	Active         bool    `json:"active" db:"active"`
	DedupeScope    string  `json:"dedupeScope" db:"dedupe_scope"`

	Children []*CatalogNode `json:"children,omitempty" db:"-"`
}

const catalogSelect = `
SELECT n.id, n.parent_id, n.title_uz, n.title_ru, n.hint_uz, n.hint_ru, n.urgent_question_uz, n.urgent_question_ru,
       n.emergency_notice_uz, n.emergency_notice_ru, n.priority, n.requires_photo, n.responsibility,
       n.supplier_contact_uz, n.supplier_contact_ru, n.service_id,
       s.title_uz AS service_title_uz, s.title_ru AS service_title_ru, s.price_type, s.price, s.unit,
       n.sla_react_min, n.sla_resolve_min, n.specialization, n.duration_min, n.sort, n.active, n.dedupe_scope
FROM catalog_nodes n
LEFT JOIN services s ON s.id = n.service_id AND s.active`

// Catalog returns the active problem catalog as a tree.
func (s *Service) Catalog(ctx context.Context) ([]*CatalogNode, error) {
	rows, _ := s.db.Query(ctx, catalogSelect+` WHERE n.active ORDER BY n.sort, n.id`)
	nodes, err := pgx.CollectRows(rows, pgx.RowToAddrOfStructByName[CatalogNode])
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]*CatalogNode, len(nodes))
	for _, n := range nodes {
		byID[n.ID] = n
	}
	roots := []*CatalogNode{} // JSON [] rather than null
	for _, n := range nodes {
		if n.ParentID == nil {
			roots = append(roots, n)
		} else if p, ok := byID[*n.ParentID]; ok {
			p.Children = append(p.Children, n)
		}
	}
	return roots, nil
}

// CatalogFlat returns every node including disabled ones, for the catalog editor.
func (s *Service) CatalogFlat(ctx context.Context) ([]CatalogNode, error) {
	rows, _ := s.db.Query(ctx, catalogSelect+` ORDER BY n.sort, n.id`)
	return pgx.CollectRows(rows, pgx.RowToStructByName[CatalogNode])
}

type CatalogInput struct {
	ParentID          *int64 `json:"parentId"`
	TitleUz           string `json:"titleUz"`
	TitleRu           string `json:"titleRu"`
	HintUz            string `json:"hintUz"`
	HintRu            string `json:"hintRu"`
	UrgentQuestionUz  string `json:"urgentQuestionUz"`
	UrgentQuestionRu  string `json:"urgentQuestionRu"`
	EmergencyNoticeUz string `json:"emergencyNoticeUz"`
	EmergencyNoticeRu string `json:"emergencyNoticeRu"`
	Priority          string `json:"priority"`
	SlaReactMin       int    `json:"slaReactMin"`
	SlaResolveMin     int    `json:"slaResolveMin"`
	Specialization    string `json:"specialization"`
	RequiresPhoto     bool   `json:"requiresPhoto"`
	Responsibility    string `json:"responsibility"`
	ServiceID         *int64 `json:"serviceId"`
	SupplierContactUz string `json:"supplierContactUz"`
	SupplierContactRu string `json:"supplierContactRu"`
	DurationMin       int    `json:"durationMin"`
	Sort              int    `json:"sort"`
	Active            bool   `json:"active"`
	DedupeScope       string `json:"dedupeScope"`
}

var priorities = map[string]bool{"emergency": true, "urgent": true, "normal": true, "planned": true}

func (s *Service) validateCatalog(ctx context.Context, id int64, in *CatalogInput) error {
	in.TitleUz, in.TitleRu = strings.TrimSpace(in.TitleUz), strings.TrimSpace(in.TitleRu)
	if in.TitleUz == "" || in.TitleRu == "" {
		return invalid("Укажите название на узбекском и русском")
	}
	if !priorities[in.Priority] {
		return invalid("Неизвестный приоритет")
	}
	switch in.Responsibility {
	case "uk", "owner":
	case "supplier":
		if strings.TrimSpace(in.SupplierContactRu) == "" || strings.TrimSpace(in.SupplierContactUz) == "" {
			return invalid("Для зоны поставщика укажите, куда обращаться (uz и ru)")
		}
	default:
		return invalid("Неизвестная зона ответственности")
	}
	if in.Responsibility != "owner" {
		in.ServiceID = nil
	}
	if in.SlaReactMin <= 0 || in.SlaResolveMin <= 0 || in.SlaResolveMin < in.SlaReactMin {
		return invalid("Сроки SLA: реакция и выполнение больше нуля, выполнение не раньше реакции")
	}
	if in.DurationMin <= 0 {
		in.DurationMin = 60
	}
	switch in.DedupeScope {
	case "":
		in.DedupeScope = "none"
	case "none", "entrance", "house":
	default:
		return invalid("Неизвестная область поиска дублей")
	}
	if in.ServiceID != nil {
		var ok bool
		if err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM services WHERE id = $1)`, *in.ServiceID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return invalid("Услуга не найдена")
		}
	}
	// The parent must exist and must not be the node itself or one of its descendants.
	for p := in.ParentID; p != nil; {
		if *p == id {
			return invalid("Узел не может быть вложен сам в себя")
		}
		var next *int64
		err := s.db.QueryRow(ctx, `SELECT parent_id FROM catalog_nodes WHERE id = $1`, *p).Scan(&next)
		if errors.Is(err, pgx.ErrNoRows) {
			return invalid("Родительский узел не найден")
		}
		if err != nil {
			return err
		}
		p = next
	}
	return nil
}

const catalogColumns = `parent_id, title_uz, title_ru, hint_uz, hint_ru, urgent_question_uz, urgent_question_ru,
	emergency_notice_uz, emergency_notice_ru, priority, sla_react_min, sla_resolve_min, specialization, requires_photo,
	responsibility, service_id, supplier_contact_uz, supplier_contact_ru, duration_min, sort, active, dedupe_scope`

func catalogArgs(in CatalogInput) []any {
	return []any{in.ParentID, in.TitleUz, in.TitleRu, nullStr(in.HintUz), nullStr(in.HintRu),
		nullStr(in.UrgentQuestionUz), nullStr(in.UrgentQuestionRu), nullStr(in.EmergencyNoticeUz), nullStr(in.EmergencyNoticeRu),
		in.Priority, in.SlaReactMin, in.SlaResolveMin, nullStr(in.Specialization), in.RequiresPhoto,
		in.Responsibility, in.ServiceID, nullStr(in.SupplierContactUz), nullStr(in.SupplierContactRu), in.DurationMin, in.Sort, in.Active,
		in.DedupeScope}
}

func (s *Service) CreateCatalogNode(ctx context.Context, in CatalogInput) (int64, error) {
	if err := s.validateCatalog(ctx, 0, &in); err != nil {
		return 0, err
	}
	var id int64
	err := s.db.QueryRow(ctx, `INSERT INTO catalog_nodes (`+catalogColumns+`)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22) RETURNING id`,
		catalogArgs(in)...).Scan(&id)
	return id, err
}

// UpdateCatalogNode edits a node. Existing requests keep their category snapshot and price.
func (s *Service) UpdateCatalogNode(ctx context.Context, id int64, in CatalogInput) error {
	if err := s.validateCatalog(ctx, id, &in); err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `UPDATE catalog_nodes SET (`+catalogColumns+`) =
		($2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23) WHERE id = $1`,
		append([]any{id}, catalogArgs(in)...)...)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func nullStr(v string) *string {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}
	return &v
}

// ---------- Price list ----------

type PriceItem struct {
	ID          int64     `json:"id" db:"id"`
	TitleUz     string    `json:"titleUz" db:"title_uz"`
	TitleRu     string    `json:"titleRu" db:"title_ru"`
	Category    string    `json:"category" db:"category"`
	CategoryUz  string    `json:"categoryUz" db:"category_uz"`
	PriceType   string    `json:"priceType" db:"price_type"`
	Price       int64     `json:"price" db:"price"`
	Unit        string    `json:"unit" db:"unit"`
	IKPU        *string   `json:"ikpu" db:"ikpu"`
	VatPercent  int       `json:"vatPercent" db:"vat_percent"`
	DurationMin int       `json:"durationMin" db:"duration_min"`
	Active      bool      `json:"active" db:"active"`
	UpdatedAt   time.Time `json:"updatedAt" db:"updated_at"`
}

type PriceInput struct {
	TitleUz     string `json:"titleUz"`
	TitleRu     string `json:"titleRu"`
	Category    string `json:"category"`
	CategoryUz  string `json:"categoryUz"`
	PriceType   string `json:"priceType"`
	Price       int64  `json:"price"`
	Unit        string `json:"unit"`
	IKPU        string `json:"ikpu"`
	VatPercent  int    `json:"vatPercent"`
	DurationMin int    `json:"durationMin"`
	Active      bool   `json:"active"`
}

func (s *Service) PriceList(ctx context.Context) ([]PriceItem, error) {
	rows, _ := s.db.Query(ctx, `SELECT id, title_uz, title_ru, category, category_uz, price_type, price, unit, ikpu, vat_percent,
		duration_min, active, updated_at FROM services ORDER BY active DESC, category, title_ru`)
	return pgx.CollectRows(rows, pgx.RowToStructByName[PriceItem])
}

// PublicPrice is a price list item as the resident sees it. NodeID is the catalog problem that orders
// this service (its path gives the questions and the photo rule); 0 when no catalog node links to it.
type PublicPrice struct {
	ID          int64  `json:"id" db:"id"`
	TitleUz     string `json:"titleUz" db:"title_uz"`
	TitleRu     string `json:"titleRu" db:"title_ru"`
	Category    string `json:"category" db:"category"`
	CategoryUz  string `json:"categoryUz" db:"category_uz"`
	PriceType   string `json:"priceType" db:"price_type"`
	Price       int64  `json:"price" db:"price"`
	Unit        string `json:"unit" db:"unit"`
	DurationMin int    `json:"durationMin" db:"duration_min"`
	NodeID      int64  `json:"nodeId" db:"node_id"`
}

func (s *Service) PublicPriceList(ctx context.Context) ([]PublicPrice, error) {
	rows, _ := s.db.Query(ctx, `
		SELECT s.id, s.title_uz, s.title_ru, s.category, s.category_uz, s.price_type, s.price, s.unit, s.duration_min,
		       COALESCE((SELECT min(n.id) FROM catalog_nodes n WHERE n.service_id = s.id AND n.active
		                   AND NOT EXISTS(SELECT 1 FROM catalog_nodes ch WHERE ch.parent_id = n.id AND ch.active)), 0) AS node_id
		FROM services s WHERE s.active ORDER BY s.category, s.title_ru`)
	return pgx.CollectRows(rows, pgx.RowToStructByName[PublicPrice])
}

func validatePrice(in *PriceInput) error {
	in.TitleUz, in.TitleRu, in.Unit = strings.TrimSpace(in.TitleUz), strings.TrimSpace(in.TitleRu), strings.TrimSpace(in.Unit)
	if in.TitleUz == "" || in.TitleRu == "" {
		return invalid("Укажите название на узбекском и русском")
	}
	switch in.PriceType {
	case "free":
		in.Price = 0
	case "fixed", "per_unit", "from":
		if in.Price <= 0 {
			return invalid("Укажите цену в сумах")
		}
	default:
		return invalid("Неизвестный тип цены")
	}
	if in.VatPercent != 0 && in.VatPercent != 12 {
		return invalid("НДС: 0 или 12%%")
	}
	if in.Unit == "" {
		in.Unit = "шт"
	}
	if in.DurationMin <= 0 {
		in.DurationMin = 60
	}
	in.IKPU = strings.TrimSpace(in.IKPU)
	if in.IKPU != "" && (len(in.IKPU) != 17 || strings.Trim(in.IKPU, "0123456789") != "") {
		return invalid("Код ИКПУ (MXIK) — 17 цифр")
	}
	return nil
}

func (s *Service) CreatePrice(ctx context.Context, in PriceInput) (int64, error) {
	if err := validatePrice(&in); err != nil {
		return 0, err
	}
	var id int64
	err := s.db.QueryRow(ctx, `INSERT INTO services (title_uz, title_ru, category, price_type, price, unit, ikpu, vat_percent, duration_min, active, category_uz)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`,
		in.TitleUz, in.TitleRu, strings.TrimSpace(in.Category), in.PriceType, in.Price, in.Unit, nullStr(in.IKPU),
		in.VatPercent, in.DurationMin, in.Active, strings.TrimSpace(in.CategoryUz)).Scan(&id)
	return id, err
}

// UpdatePrice changes a price list item. Requests keep the price agreed with the resident.
func (s *Service) UpdatePrice(ctx context.Context, id int64, in PriceInput) error {
	if err := validatePrice(&in); err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `UPDATE services SET title_uz=$2, title_ru=$3, category=$4, price_type=$5, price=$6, unit=$7,
		ikpu=$8, vat_percent=$9, duration_min=$10, active=$11, category_uz=$12, updated_at=now() WHERE id=$1`,
		id, in.TitleUz, in.TitleRu, strings.TrimSpace(in.Category), in.PriceType, in.Price, in.Unit, nullStr(in.IKPU),
		in.VatPercent, in.DurationMin, in.Active, strings.TrimSpace(in.CategoryUz))
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}
