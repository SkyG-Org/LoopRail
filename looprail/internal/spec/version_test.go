package spec

import "testing"

func TestParseVersion(t *testing.T) {
	for in, want := range map[string]SpecVersion{
		"0.1.0":    {Major: 0, Minor: 1, Patch: 0},
		"1.2.3":    {Major: 1, Minor: 2, Patch: 3},
		"10.20.30": {Major: 10, Minor: 20, Patch: 30},
	} {
		got, err := ParseVersion(in)
		if err != nil || got != want {
			t.Errorf("ParseVersion(%q) = %v, %v; want %v", in, got, err, want)
		}
		if got.String() != in {
			t.Errorf("%q prints as %q", in, got.String())
		}
	}
	for _, in := range []string{"", "0.1", "v0.1", "v0.1.0", "0.1.0-rc1", "0.1.0+b", "1.2.3.4", "01.1.0", "0.01.0", "0..1", "a.b.c", "-1.0.0", " 0.1.0", "0.1.0 ", "+1.0.0"} {
		if v, err := ParseVersion(in); err == nil {
			t.Errorf("ParseVersion(%q) = %v, want an error", in, v)
		}
	}
}

func TestCompareVersions(t *testing.T) {
	for _, tt := range []struct {
		a, b string
		want int
	}{
		{"1.2.3", "1.2.3", 0},
		{"1.2.3", "1.2.4", -1},
		{"1.3.0", "1.2.9", 1},
		{"2.0.0", "1.9.9", 1},
		{"0.10.0", "0.9.0", 1},
	} {
		if got := mustParseVersion(tt.a).Compare(mustParseVersion(tt.b)); got != tt.want {
			t.Errorf("%s vs %s = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}

func TestSupportedBy(t *testing.T) {
	reader := mustParseVersion("1.2.3")
	for v, want := range map[string]bool{
		"1.0.1": true,
		"1.2.0": true,
		"1.2.3": true,
		"1.2.4": false,
		"1.3.0": false,
		"0.3.5": false,
		"2.0.1": false,
	} {
		if got := mustParseVersion(v).SupportedBy(reader); got != want {
			t.Errorf("1.2.3 reads %s = %v, want %v", v, got, want)
		}
	}
}

func TestSupportsCurrent(t *testing.T) {
	if !Supports(Current()) || Current().String() != Version {
		t.Errorf("this looprail does not read its own spec %s", Version)
	}
	if Supports(SpecVersion{Major: Current().Major, Minor: Current().Minor + 1}) {
		t.Error("this looprail reads a newer minor")
	}
}
