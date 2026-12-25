package domain

import "testing"

func TestParseCode(t *testing.T) {
	const gtin = "04006381333931" // EAN-13 4006381333931
	cases := []struct {
		in, kind, key, serial string
	}{
		{"4006381333931", "barcode", "G:" + gtin, ""},
		{" 4006381333931\n", "barcode", "G:" + gtin, ""},
		{"4006381333932", "text", "S:4006381333932", ""}, // wrong check digit: a serial number, not goods
		{"(01)04006381333931(21)AB-12", "gs1", "G:" + gtin, "AB-12"},
		{"]d20104006381333931" + "21XYZ9\x1d10LOT", "gs1", "G:" + gtin, "XYZ9"},
		{"0104006381333931" + "17270101" + "21S1", "gs1", "G:" + gtin, "S1"},
		{"0104006381333931" + "10LOT7\x1d21S2", "gs1", "G:" + gtin, "S2"},
		{"https://id.gs1.org/01/04006381333931/21/777", "gs1", "G:" + gtin, "777"},
		{"SN 0012-ab", "text", "S:SN0012AB", ""},
		{"aio:m:15", "label", "L:M:15", ""},
		{"00000000", "text", "S:00000000", ""},
	}
	for _, c := range cases {
		got := ParseCode(c.in)
		if got.Kind != c.kind || got.Key != c.key || got.Serial != c.serial {
			t.Errorf("ParseCode(%q) = %+v; want kind %s key %s serial %q", c.in, got, c.kind, c.key, c.serial)
		}
	}
	if l := ParseCode("AIO:T:7"); l.Label != "tool" || l.ID != 7 {
		t.Errorf("tool label: %+v", l)
	}
	if ParseCode("   ").Key != "" {
		t.Error("an empty code must have no key")
	}
	if MakerPrefix(gtin) != "40063813" || MakerPrefix("02012345678900") != "" {
		t.Errorf("maker prefix: %q", MakerPrefix(gtin))
	}
}
