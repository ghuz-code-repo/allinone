package domain

import (
	"errors"
	"strings"
)

// Cadastral numbers of Uzbekistan as people have them in their documents.
//
//	new form (Cabinet of Ministers resolution No. 555 of 09.09.2024), an apartment:
//	    AA:VV:SS:DD:EE:GGGGG:HHH      region : district : zone : massif : block : building (5) : apartment (3), 18 digits
//	    a part of a non-residential building is written with a slash: AA:VV:SS:DD:EE:GGGGG/HHH
//	old form (resolution No. 492, not in force since 12.09.2024, still printed in older documents):
//	    AA:BB:CC:DD:EE:FFFF:GGGG:HHH  the same five groups : land plot (4) : building (4) : apartment (3), 21 digits
//
// A premise may have both numbers in the registry: residents enter the one from their own document.
var (
	cadastreNew = []int{2, 2, 2, 2, 2, 5, 3}
	cadastreOld = []int{2, 2, 2, 2, 2, 4, 4, 3}
)

var (
	ErrCadastreEmpty  = errors.New("Укажите кадастровый номер")
	ErrCadastreFormat = errors.New("Кадастровый номер — 18 цифр вида 10:01:01:01:01:00012:045 или 21 цифра старого образца вида 10:01:01:01:01:0001:0001:045")
	ErrCadastreNoFlat = errors.New("Это номер здания или участка: не хватает номера квартиры — последних трёх цифр")
)

// ParseCadastre reads a cadastral number typed by a person: separators may be colons, slashes, dashes, spaces or dots,
// leading zeros inside a group may be missing, and the separators may be left out altogether.
// It returns the canonical form for display and the key for comparison (digits only, so ":045" and "/045" are the same).
func ParseCadastre(s string) (value, key string, err error) {
	groups := strings.FieldsFunc(s, func(r rune) bool { return r < '0' || r > '9' })
	if len(groups) == 0 {
		return "", "", ErrCadastreEmpty
	}
	slash := strings.Contains(s, "/")
	switch len(groups) {
	case len(cadastreNew):
		if len(groups[5]) == 4 && len(groups[6]) == 4 { // old number of a building: plot and building, no apartment
			return "", "", ErrCadastreNoFlat
		}
		if g, ok := padGroups(groups, cadastreNew); ok {
			return joinCadastre(g, slash), strings.Join(g, ""), nil
		}
		return "", "", ErrCadastreFormat
	case len(cadastreOld):
		if g, ok := padGroups(groups, cadastreOld); ok {
			return joinCadastre(g, false), strings.Join(g, ""), nil
		}
		return "", "", ErrCadastreFormat
	}
	digits := strings.Join(groups, "")
	switch {
	case len(digits) == 18:
		g := splitDigits(digits, cadastreNew)
		return joinCadastre(g, slash), digits, nil
	case len(digits) == 21:
		return joinCadastre(splitDigits(digits, cadastreOld), false), digits, nil
	case len(groups) == 6 && len(digits) >= 14 && len(digits) <= 15: // a land plot or a whole building
		return "", "", ErrCadastreNoFlat
	}
	return "", "", ErrCadastreFormat
}

func padGroups(groups []string, widths []int) ([]string, bool) {
	out := make([]string, len(groups))
	for i, g := range groups {
		if len(g) > widths[i] {
			return nil, false
		}
		out[i] = strings.Repeat("0", widths[i]-len(g)) + g
	}
	return out, true
}

func splitDigits(digits string, widths []int) []string {
	out := make([]string, 0, len(widths))
	for _, w := range widths {
		out = append(out, digits[:w])
		digits = digits[w:]
	}
	return out
}

func joinCadastre(groups []string, slash bool) string {
	last := len(groups) - 1
	sep := ":"
	if slash {
		sep = "/"
	}
	return strings.Join(groups[:last], ":") + sep + groups[last]
}
