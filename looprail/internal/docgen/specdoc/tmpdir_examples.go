package specdoc

const (
	exTmpSpec = "\n[metadata]\nspec_version = \"0.7.0\"\nname = \"x\"\n"
	exTmpBase = exTmpSpec + exShell
)

// tmpdirExamples show [config.tmpdirs], and break the rules of its entries.
var tmpdirExamples = []example{
	{
		Name: "tmpdirs", Section: "tmpdirs",
		Title: "A run that gives its steps a temp folder, a folder for a tool of its own, and a Go build cache of at most 15 GB that every child looprail shares. The child declares nothing, and its steps still see `TMPDIR` and `GOCACHE`, but not `MYTMPFOLDER`.",
		TOML: `
[metadata]
spec_version = "0.7.0"
name = "build"

[config.tmpdirs]
TMPDIR = {}
MYTMPFOLDER = { share = false }
GOCACHE = { max_size = "15GB" }

[[step.build]]
kind = "shell"
description = "Builds the module."
run = ["go build ./..."]

[[step.tests]]
kind = "looprail"
description = "Runs the tests, with the same Go cache."
needs = ["build"]
looprail = "looprails/tests.toml"
`,
		Files: map[string]string{"looprails/tests.toml": `
[metadata]
spec_version = "0.7.0"
name = "tests"

[[step.test]]
kind = "shell"
description = "Runs the tests."
run = ["go test ./..."]
`},
	},
	{
		Name: "tmpdirs-headers", Section: "tmpdirs",
		Title: "The same table as headers.",
		TOML: `
[metadata]
spec_version = "0.7.0"
name = "headers"

[config.tmpdirs.TMPDIR]

[config.tmpdirs.MYTMPFOLDER]
share = false

[config.tmpdirs.GOCACHE]
max_size = "15GB"

[[step.a]]
kind = "shell"
description = "Runs a."
run = ["true"]
`,
	},
	{
		Name: "tmpdirs-fail", Section: "tmpdirs",
		Title: "A folder whose files a later step needs, which stops the run rather than lose them.",
		TOML: `
[metadata]
spec_version = "0.7.0"
name = "work"

[config.tmpdirs]
WORKDIR = { max_size = "2GiB", on_full = "fail" }

[[step.a]]
kind = "shell"
description = "Runs a."
run = ["true"]
`,
	},
	{Name: "tmpdir-name", Rule: "tmpdir-name", TOML: exTmpBase + "\n[config.tmpdirs]\n\"1A\" = {}\n", Err: "config.tmpdirs.1A: a variable's name is letters, digits and _, not starting with a digit", SchemaRejects: true},
	{Name: "tmpdir-reserved", Rule: "tmpdir-reserved", TOML: exTmpBase + "\n[config.tmpdirs]\nPATH = {}\n", Err: "config.tmpdirs.PATH: PATH is reserved; a temp folder may not be one of PATH, PWD, or start with LOOPRAIL_, which looprail uses itself", SchemaRejects: true},
	{Name: "tmpdir-unknown-key", Rule: "tmpdir-unknown-key", TOML: exTmpBase + "\n[config.tmpdirs]\nTMPDIR = { size = \"1GB\" }\n", Err: `config.tmpdirs.TMPDIR.size: "size" is not a tmpdir key; use max_size, on_full or share`, SchemaRejects: true},
	{Name: "tmpdir-max-size", Rule: "tmpdir-max-size", TOML: exTmpBase + "\n[config.tmpdirs]\nGOCACHE = { max_size = \"15\" }\n", Err: `config.tmpdirs.GOCACHE.max_size: "15" is not a size`, SchemaRejects: true},
	{Name: "tmpdir-max-size-zero", Rule: "tmpdir-max-size", TOML: exTmpBase + "\n[config.tmpdirs]\nGOCACHE = { max_size = \"0GB\" }\n", Err: `config.tmpdirs.GOCACHE.max_size: "0GB" is not a size`},
	{Name: "tmpdir-on-full", Rule: "tmpdir-on-full", TOML: exTmpBase + "\n[config.tmpdirs]\nGOCACHE = { max_size = \"15GB\", on_full = \"stop\" }\n", Err: `config.tmpdirs.GOCACHE.on_full: "stop" is not evict or fail`, SchemaRejects: true},
	{Name: "tmpdir-on-full-size", Rule: "tmpdir-on-full-size", TOML: exTmpBase + "\n[config.tmpdirs]\nTMPDIR = { on_full = \"fail\" }\n", Err: "config.tmpdirs.TMPDIR.on_full: needs max_size, which says when the folder is full"},
	{Name: "tmpdir-share-type", Rule: "toml-type", TOML: exTmpBase + "\n[config.tmpdirs]\nTMPDIR = { share = \"no\" }\n", Err: "config.tmpdirs.TMPDIR.share: line 12: is a string, but must be true or false", SchemaRejects: true},
	{Name: "tmpdir-spec-since", Rule: "spec-since", TOML: exBase + "\n[config.tmpdirs]\nTMPDIR = {}\n", Err: "config.tmpdirs: needs spec_version 0.7.0; this file declares 0.1.0"},
}
