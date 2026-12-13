package userconfig

// The keys of the run pages' look, which their Theme dialog sets.
const (
	KeyThemeMode   = "web.theme_mode"
	KeyThemeStyle  = "web.theme_style"
	KeyColorVision = "web.color_vision"
)

// The values each key of the look takes, the first its default: the mode
// (auto follows the device), the style, one of the pages' palettes, and the
// colour vision the kind and state colours are moved apart for.
var (
	ThemeModes   = []string{"auto", "light", "dark"}
	ThemeStyles  = []string{"autumn", "hearth", "oat", "ink-and-cream", "clay", "moss", "plum", "harbour", "tidewater", "kingfisher", "letterpress"}
	ColorVisions = []string{"none", "protanopia", "deuteranopia", "tritanopia"}
)

// Theme is the look of the run pages, as web.theme_mode, web.theme_style
// and web.color_vision keep it.
type Theme struct {
	Mode   string `json:"mode"`
	Style  string `json:"style"`
	Vision string `json:"vision"`
}

// DefaultTheme is the look with no key set: auto, autumn and the standard
// colours.
func DefaultTheme() Theme {
	return Theme{Mode: ThemeModes[0], Style: ThemeStyles[0], Vision: ColorVisions[0]}
}

// keys pairs each key of the look with its value in t.
func (t *Theme) keys() []struct {
	name  string
	value *string
} {
	return []struct {
		name  string
		value *string
	}{{KeyThemeMode, &t.Mode}, {KeyThemeStyle, &t.Style}, {KeyColorVision, &t.Vision}}
}

// Check says why t holds a value its key does not take.
func (t Theme) Check() error {
	for _, k := range t.keys() {
		key, _ := Lookup(k.name)
		if err := key.Check(*k.value); err != nil {
			return err
		}
	}
	return nil
}

// ReadTheme is the look home's config file keeps, each key it does not set
// at its default. A file that does not load is an error, with the default
// look.
func ReadTheme(home string) (Theme, error) {
	t := DefaultTheme()
	f, err := Load(home)
	if err != nil {
		return t, err
	}
	for _, k := range t.keys() {
		if v, _, ok := f.Value(k.name); ok {
			if s, isString := v.(string); isString {
				*k.value = s
			}
		}
	}
	return t, nil
}

// SaveTheme writes t to home's config file, under its lock, as Update
// does: each key at its default is unset, so a file that holds none of
// them is not written. A value its key does not take writes nothing.
func SaveTheme(home string, t Theme) error {
	if err := t.Check(); err != nil {
		return err
	}
	def := DefaultTheme()
	_, err := Update(home, func(e *Editor) error {
		defaults := def.keys()
		for i, k := range t.keys() {
			var err error
			if *k.value == *defaults[i].value {
				err = e.Unset(k.name)
			} else {
				err = e.Set(k.name, *k.value)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
	return err
}
