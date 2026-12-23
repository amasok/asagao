package richtext

import "testing"

// What a comment leaves open would hide the signature after it (Issue #327).
func TestGitHubEndShown(t *testing.T) {
	const end = "— asagao から `mcp:claude` が作成\n\n<!-- asagao:send:aaaaaaaaaaaaaaaaaaaaaa -->"
	for text, want := range map[string]bool{
		"LGTM": true,
		"# a\n\n- b\n- c\n\n> d\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n---\n\nhttps://example.com <br> **x**": true,
		"```php\n<?php\n<!--\n```":                                true,
		"`<!--` と `<details>`":                                    true,
		"a < b, x <- y, List<String":                              true,
		"<details>\n<summary>log</summary>\n\nx\n\n</details>":    true,
		"`<style>` と `<svg>`\n\n```html\n<!-- x --><script>\n```": true,
		"<!-- a note -->\n\nx":                                    false,
		"x <!-- -- <details> -->":                                 false,
		"<style><!--</style>":                                     false,
		"<style><details></style>":                                false,
		"<xmp><details></xmp>":                                    false,
		"<NOSCRIPT><details></NOSCRIPT>":                          false,
		"<div><svg><![CDATA[></svg></div>":                        false,
		"<p align=\"center\">\n\nx\n\n</p>":                       true,
		"    <!--":                                                true, // code
		"LGTM\n\n<!--":                                            false,
		"LGTM\n\n   <!-- x":                                       false,
		"<?php":                                                   false,
		"<!DOCTYPE":                                               false,
		"<![CDATA[":                                               false,
		"```":                                                     false,
		"~~~~\nx\n~~~":                                            false,
		"<details><summary>x</summary>":                           false,
		"x <details> y":                                           false,
		"<details/>":                                              false,
		"<details><table></details></table>":                      false,
		"<details title=\"</details>\">":                          false,
		"<details>\n\n<!-- </details> -->":                        false,
		"<div>\n<!--":                                             false,
		"<asagao-end>\n\n<details>":                               false,
		"<pre>":                                                   false,
		"<textarea>":                                              false,
		"<div title=\"":                                           false,
		"- x\n  ```\n<!--":                                        false, // (the list ended: not a fence)
		"</div>":                                                  false,
	} {
		if got := (Converter{}).GitHubEndShown(text+"\n\n"+end, end); got != want {
			t.Errorf("%q: %v, want %v", text, got, want)
		}
	}
	if (Converter{}).GitHubEndShown("x", end) || (Converter{}).GitHubEndShown("x", "") {
		t.Error("an end the body has not")
	}
}
