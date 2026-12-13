package events

// Migrated is the migrated event: what an update of the files of an older
// spec major wrote.
type Migrated struct {
	Event string `json:"event"`
	// File is the looprail the run was started on.
	File string `json:"file"`
	// To is the spec version the files were updated to.
	To    string         `json:"to_version"`
	Files []MigratedFile `json:"files"`
	// ByHand counts the places of every file left by hand: the run starts
	// only when it is 0.
	ByHand int `json:"by_hand"`
}

// MigratedFile is one file an update wrote.
type MigratedFile struct {
	Path string `json:"path"`
	// Backup is the copy of the file as it was, empty when it got none.
	Backup string `json:"backup,omitempty"`
	// ByHand counts the file's places left by hand.
	ByHand int `json:"by_hand"`
}

func init() {
	register(entry{
		order: 7, name: "migrated", direction: DirEvent,
		summary: "After the run updated the files of an older spec major and before it loads them again: once a migrate reply with update true wrote them, or --migrate auto did.",
		details: []string{
			"When by_hand is 0 the run goes on to the confirm event when it sends one, as with --web or the terminal UI, and to the inputs event or the first step otherwise, as with --std.",
			"Otherwise it ends before any step, and each place left by hand is the migrate event's.",
		},
		example: Migrated{Event: "migrated", File: "looprail.toml", To: "1.0.0", ByHand: 1,
			Files: []MigratedFile{
				{Path: "looprail.toml"},
				{Path: "review.toml", Backup: "review.toml.0.9.0.bak", ByHand: 1},
			},
		},
		fields: map[string]Doc{
			"event":      {Type: "string", What: "Always migrated."},
			"file":       {Type: "string", What: "The looprail the run was started on."},
			"to_version": {Type: "string", What: "The spec version the files were updated to."},
			"by_hand":    {Type: "integer", What: "The count of the places of every file left by hand. The run starts only when it is 0."},

			"files":         {Type: "array", What: "One entry per file the update wrote, the looprail first."},
			"files.path":    {Type: "string", What: "The file's path."},
			"files.backup":  {Type: "string", What: "The path of the copy of the file as it was, which a file git does not track gets. Absent when it got none."},
			"files.by_hand": {Type: "integer", What: "The count of the file's places left by hand."},
		},
	})
}
