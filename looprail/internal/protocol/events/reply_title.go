package events

// TitleReply is the title reply: a person's title for the run.
type TitleReply struct {
	ReplyMeta
	Title string `json:"title"`
}

func init() {
	register(entry{
		order: 60, name: "title", direction: DirReply, key: "title",
		summary: "Sets the run's title a person gives, while the run goes.",
		details: []string{
			"The title is kept on one line of at most 80 characters, with control characters dropped and the values of the variables the file's steps take as {{ env.<NAME> }} hidden.",
			"The run keeps it in its folder, sends the run event with it, and its operator sets no title while it stands.",
			"An empty title clears it, and the operator's last title is the run's again.",
			"Anything but a string gets bad input with field title, and one while the run takes none, before its folder is known or once it ended, gets not waiting.",
		},
		example: TitleReply{ReplyMeta: ReplyMeta{ID: "r4"}, Title: "Fix the login fixture"},
		fields: map[string]Doc{
			"title": {Type: "string", What: "The run's title, or empty to clear a person's title and give the title back to the operator."},
		},
	})
}
