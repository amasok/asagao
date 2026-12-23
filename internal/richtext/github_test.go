package richtext

import (
	"strings"
	"testing"
)

// What a comment leaves open would hide the signature after it (Issue #327).
func TestGitHubEndShown(t *testing.T) {
	const end = "— asagao から `mcp:claude` が作成\n\n<!-- asagao:send:aaaaaaaaaaaaaaaaaaaaaa -->"
	for text, want := range map[string]bool{
		"LGTM": true,
		"# a\n\n- b\n- c\n\n> d\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n---\n\nhttps://example.com <br> **x**": true,
		"```php\n<?php\n<!--\n```": true,
		"`<!--` と `<details>`":     true,
		"a < b, x <- y, 1<2, <3, <https://example.com/a>, <a@example.com>": true,
		"List<String> と `List<String>`":                                    false, // an element <string>
		"`List<String>` と `a<b`":                                           true,
		"i<n":                                                              false,
		// goldmark takes these as text, GitHub as the start of a block of HTML
		"x\n\n<div\ttitle=\"":         false,
		"x\n\n</div\ttitle=\"":        false,
		"x\n\n<source title=\"":       false,
		"x\n\n- <p\ttitle='":          false,
		"x\n\n> </li\ttitle='":        false,
		"x\n<table\ttitle=\"":         false,
		"[a]: b \"\n<div\tt=\"":       false, // in a link's title
		"<div title=\"a\nb\">x</div>": false, // a tag on two lines
		// code: only where its ends are plain
		"```go\nfunc F() {\n\tvar x List<T>\n\t// <!--\n}\n```": true,
		"  ```\n  <!--\n  ```": false, // neither at the left end nor in a list
		"1. x\n   - y\n\n     ```\n     <a\n     ```\n   - `<b>` <kbd>z</kbd>": true,
		// lists, quotes, tables and footnotes that end elsewhere for GitHub
		"a `\n|-|-|\n`<details>`":                                 false,
		"``|`</details>`|b|\n|-|-|\n|`<details>`|x|":              false,
		"|`<br>`|b|\n|-|-|\n|`</details>`|x|\n<br>\n``` <!-- ```": false,
		"- [ ] \nb\n    ```\n    <details>\n\n    ```":            false,
		"+ * \tx\ny\n    ```\n    <details>\n\n    ```":           false,
		"<details>\n\n- [ ] \nb\n\n    x</details>":               false,
		"x[^1]\n\n[^1]: note\n<br>\n```\n<details>\n```":          false,
		"x\n\n[^1]: note\n<br>\n`<!--`":                           false,
		"a|b\n-|-\n===\n<br>\n`<!--`":                             false,
		"a|b\n-|-\n===\n<br>\n```\n<!--\n```":                     false,
		"[a]:\na\n-|\n<br>\n`<details>`":                          false,
		"a\n<br>\nb\n\n`<!--`":                                    true,
		"- [a](b)\n\n  ```\n  <b>\n  ```":                         true,
		// a fence whose end GitHub may see elsewhere
		"<details>\n\n- [ ] \nb\n\n   ```html\n   x\n     ```\n\n</details>": false,
		"- [ ] \nb\n\n   ```mermaid\n   x\n     ```":                         false,
		"- [ ] \n<https://e.com>\n    ````html\n   ```mermaid\n    ````":     false,
		"- ```\n  x\n  ```": true,
		"<details>\n\n[a]: b 'c\na|b\n-|-\n`<b>`\n- \n  ```html\n x\n  ```\n</details>":                        false,
		"<details>\n\n- [ ] \n`<b>`\n10. a\n    ```\n        <details>\n    \n    ```\n`<b>`\n- a\n</details>": false,
		"1. a\n   ```\n   <a\n   ```\n2. b\n   ```\n   <a\n   ```":                                             true,
		"a|b\n-|-\n===\n<br>\n\u3000\n`<!--`":                                                                  false, // not a blank line
		"a|b\n-|-\n===\n<br>\n\u00a0\n`<details>`":                                                             false,
		"<details>\n\na\n<search></search>\n`</details>`":                                                      false,
		"<details>\n\na|b|c\n<meta>\n\u00a0\n```mermaid\n\n</details>\n```":                                    false,
		"<details>\n\n<pre/>\n\n`</pre></details>`":                                                            false,
		"\ufeff<br>\n`<!--`":                                false,
		"\ufeff<br>\n`<details>`":                           false,
		"\ufeff```mermaid\nx":                               false,
		"a<br/>b":                                           true,
		"<b>\n\n* * \n\n  </b>\n```":                        false,
		"> *\t   `\tx\na | b\n-|-\n`<details>` | x":         false, // a backquote in code of a list
		"<details>\n\n> - a\n\n```sh\nx\n```\n\n</details>": true,
		// a fence without its end, that GitHub may leave open
		"- [ ] \nb\n\n   ```mermaid\n   x":      false,
		"+ * \tx\ny\n\n   ```mermaid\nx":        false,
		"- a\n[^1]: note\n   ```mermaid":        false,
		"> ```\n> x\n> ```\n\ny":                true,
		"- a\n    ```sh\n    ls\n    ```":       true,
		"- x\n\n  ```html\n  <div>\n  ```\n- y": true,
		"````md\n```\n<!--\n```\n````":          true,
		"```\n<!--\n \t```\nx\n```":             false,
		"> ```\n> <!--\n> ```":                  false,
		"```\n<!--\n  ```\n":                    false,
		"```<div\nx\n```":                       false,
		"\t<!--":                                false,
		"x `a\n<div\t` y":                       false,
		"x `\n<div\t\n` y":                      false,
		strings.Repeat("`", 90) + "<details>" + strings.Repeat("`", 90): false,
		// what takes backquotes or lines away for GitHub only
		"\\<https://e.com>|`<details>`|b|\n|-|-|\n|`<!--`|x|": false,
		"- a\n<br>\n|`<br>`|b|\n|-|-|\n|`<!--`|x|":            false,
		"`https://example.com/` と `<b>`":                      true,
		"```\nx\r```\r```":                                    false,
		// an element's end GitHub would take out of the text
		"<details>\n\n[^1]: </details>":                                      false,
		"<details>\n\n$</details>$":                                          false,
		"<details><summary>x</summary>\n\n```sh\necho $A\n```\n\n</details>": true,
		"a <br> $5": true,
		"<details>\n<summary>log</summary>\n\nx\n\n</details>":    true,
		"`<style>` と `<svg>`\n\n```html\n<!-- x --><script>\n```": true,
		"<!-- a note -->\n\nx":               false,
		"x <!-- -- <details> -->":            false,
		"<style><!--</style>":                false,
		"<style><details></style>":           false,
		"<xmp><details></xmp>":               false,
		"<NOSCRIPT><details></NOSCRIPT>":     false,
		"<div><svg><![CDATA[></svg></div>":   false,
		"<p align=\"center\">\n\nx\n\n</p>":  true,
		"    <!--":                           true, // code
		"LGTM\n\n<!--":                       false,
		"LGTM\n\n   <!-- x":                  false,
		"<?php":                              false,
		"<!DOCTYPE":                          false,
		"<![CDATA[":                          false,
		"```":                                false,
		"~~~~\nx\n~~~":                       false,
		"<details><summary>x</summary>":      false,
		"x <details> y":                      false,
		"<details/>":                         false,
		"<details><table></details></table>": false,
		"<details title=\"</details>\">":     false,
		"<details>\n\n<!-- </details> -->":   false,
		"<div>\n<!--":                        false,
		"<asagao-end>\n\n<details>":          false,
		"<pre>":                              false,
		"<textarea>":                         false,
		"<div title=\"":                      false,
		"- x\n  ```\n<!--":                   false, // (the list ended: not a fence)
		"</div>":                             false,
	} {
		if got := (Converter{}).GitHubEndShown(text+"\n\n"+end, end); got != want {
			t.Errorf("%q: %v, want %v", text, got, want)
		}
	}
	if (Converter{}).GitHubEndShown("x", end) || (Converter{}).GitHubEndShown("x", "") {
		t.Error("an end the body has not")
	}
}
