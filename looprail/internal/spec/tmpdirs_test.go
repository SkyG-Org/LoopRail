package spec

import "testing"

func TestParseSize(t *testing.T) {
	for _, tt := range []struct {
		in   string
		want int64
		ok   bool
	}{
		{"1B", 1, true},
		{"15GB", 15e9, true},
		{"1.5GiB", 3 << 29, true},
		{"2KiB", 2048, true},
		{"3TB", 3e12, true},
		{"15", 0, false},
		{"15 GB", 0, false},
		{"15gb", 0, false},
		{"0GB", 0, false},
		{"-1GB", 0, false},
		{"GB", 0, false},
		{"1PB", 0, false},
		{"99999999999TiB", 0, false},
	} {
		got, ok := ParseSize(tt.in)
		if got != tt.want || ok != tt.ok {
			t.Errorf("ParseSize(%q) = %d, %v; want %d, %v", tt.in, got, ok, tt.want, tt.ok)
		}
	}
}

func TestTmpdirRules(t *testing.T) {
	const head = "[metadata]\nspec_version = \"1.0.0\"\nname = \"x\"\n\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n\n[config.tmpdirs]\n"
	for _, tt := range []struct {
		name, tmpdirs, field, rule string
	}{
		{"empty entry", "TMPDIR = {}\n", "", ""},
		{"all settings", "GOCACHE = { max_size = \"1.5GiB\", on_full = \"fail\", share = false }\n", "", ""},
		{"digit first", "\"1A\" = {}\n", "config.tmpdirs.1A", "tmpdir-name"},
		{"reserved prefix", "LOOPRAIL_X = {}\n", "config.tmpdirs.LOOPRAIL_X", "tmpdir-reserved"},
		{"reserved PWD", "PWD = {}\n", "config.tmpdirs.PWD", "tmpdir-reserved"},
		{"unknown key", "TMPDIR = { size = \"1GB\" }\n", "config.tmpdirs.TMPDIR.size", "tmpdir-unknown-key"},
		{"no unit", "TMPDIR = { max_size = \"15\" }\n", "config.tmpdirs.TMPDIR.max_size", "tmpdir-max-size"},
		{"bad on_full", "TMPDIR = { max_size = \"1GB\", on_full = \"stop\" }\n", "config.tmpdirs.TMPDIR.on_full", "tmpdir-on-full"},
		{"on_full alone", "TMPDIR = { on_full = \"evict\" }\n", "config.tmpdirs.TMPDIR.on_full", "tmpdir-on-full-size"},
		{"share type", "TMPDIR = { share = \"no\" }\n", "config.tmpdirs.TMPDIR.share", "toml-type"},
	} {
		_, err := Parse([]byte(head+tt.tmpdirs), Source{})
		if tt.rule == "" {
			if err != nil {
				t.Errorf("%s: %v", tt.name, err)
			}
			continue
		}
		errs, _ := err.(Errors)
		if !hasError(errs, tt.field, tt.rule) {
			t.Errorf("%s: %v, want %s from %s", tt.name, err, tt.field, tt.rule)
		}
	}
}

func TestTmpdirDefaults(t *testing.T) {
	var d Tmpdir
	if !d.Shared() || !d.Evicts() || d.Bytes() != 0 {
		t.Errorf("an empty entry is shared, evicts and has no limit; got %+v", d)
	}
	no := false
	d = Tmpdir{MaxSize: "1KB", OnFull: OnFullFail, Share: &no}
	if d.Shared() || d.Evicts() || d.Bytes() != 1000 {
		t.Errorf("got %+v", d)
	}
}
