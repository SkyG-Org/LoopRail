package highlight

import "testing"

func TestHTML(t *testing.T) {
	cases := []struct {
		name, lang, code, want string
	}{
		{
			"toml header", "toml", `[[steps]] # first`,
			`[[<span class="tk-h">steps</span>]] <span class="tk-c"># first</span>`,
		},
		{
			"toml comment at the start of a line", "toml", `# llm=<index>, "so" it 3 moves`,
			`<span class="tk-c"># llm=&lt;index&gt;, &#34;so&#34; it 3 moves</span>`,
		},
		{
			"toml indented comment and comment after a value", "toml", "  # top\nx = 1 # one",
			"  <span class=\"tk-c\"># top</span>\n" +
				`<span class="tk-k">x</span> = <span class="tk-n">1</span> <span class="tk-c"># one</span>`,
		},
		{
			"toml key and string with a template", "toml", `prompt = "fix {{ inputs.task }}"`,
			`<span class="tk-k">prompt</span> = <span class="tk-s">&#34;fix <span class="tk-t">{{ inputs.task }}</span>&#34;</span>`,
		},
		{
			"toml number, bool and inline table", "toml", `retry = { max = 3, on = true }`,
			`<span class="tk-k">retry</span> = { <span class="tk-k">max</span> = <span class="tk-n">3</span>, <span class="tk-k">on</span> = <span class="tk-b">true</span> }`,
		},
		{
			"toml multi-line string", "toml", "brief = \"\"\"\nuse # here\n\"\"\"\nx = 1",
			"<span class=\"tk-k\">brief</span> = <span class=\"tk-s\">&#34;&#34;&#34;</span>\n" +
				"<span class=\"tk-s\">use # here</span>\n" +
				"<span class=\"tk-s\">&#34;&#34;&#34;</span>\n" +
				"<span class=\"tk-k\">x</span> = <span class=\"tk-n\">1</span>",
		},
		{
			"shell", "sh", `$ looprail run --web change.toml # go`,
			`$ <span class="tk-h">looprail</span> run <span class="tk-k">--web</span> change.toml <span class="tk-c"># go</span>`,
		},
		{
			"shell pipe, string and variable", "bash", `FOO=1 echo "$HOME" | grep -c x`,
			`FOO=1 <span class="tk-h">echo</span> <span class="tk-s">&#34;$HOME&#34;</span> | <span class="tk-h">grep</span> <span class="tk-k">-c</span> x`,
		},
		{
			"shell variable", "shell", `cd $TOP`,
			`<span class="tk-h">cd</span> <span class="tk-t">$TOP</span>`,
		},
		{
			"json", "json", `{"a": "b", "n": -1.5, "ok": null}`,
			`{<span class="tk-k">&#34;a&#34;</span>: <span class="tk-s">&#34;b&#34;</span>, <span class="tk-k">&#34;n&#34;</span>: <span class="tk-n">-1.5</span>, <span class="tk-k">&#34;ok&#34;</span>: <span class="tk-b">null</span>}`,
		},
		{
			"unknown language", "go", `a < b && "c"`,
			`a &lt; b &amp;&amp; &#34;c&#34;`,
		},
		{
			"escapes inside tokens", "toml", `k = "<b>"`,
			`<span class="tk-k">k</span> = <span class="tk-s">&#34;&lt;b&gt;&#34;</span>`,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := HTML(c.lang, c.code); got != c.want {
				t.Errorf("HTML(%q, %q)\n got %s\nwant %s", c.lang, c.code, got, c.want)
			}
		})
	}
}

func TestLang(t *testing.T) {
	for name, want := range map[string]string{"a.toml": "toml", "a.json": "json", "a.sh": "shell", "a.md": ""} {
		if got := Lang(name); got != want {
			t.Errorf("Lang(%q) = %q, want %q", name, got, want)
		}
	}
}
