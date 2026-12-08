package privfile

import "github.com/amasok/asagao/internal/i18n"

// The errors of writing a private file and checking a folder, in both languages (Issue
// #184).
var (
	tSymlink    = i18n.New("%s はシンボリックリンクです。リンク先を書き換えないよう、書き出しません（別のファイル名を指定してください）", "%s is a symbolic link: it is not written, so that what it points to is not changed (give another file name)")
	tNotRegular = i18n.New("%s はふつうのファイルではないため、書き出しません", "%s is not a regular file, so it is not written")

	tOutDirName   = i18n.New("書き出しのフォルダ", "the output folder")
	tOutDirAdvice = i18n.New("書き出し専用のフォルダを作って渡してください", "make a folder only for these files and give it")

	tDirMissing   = i18n.New("%s %s が見つかりません: %w", "%s %s is not found: %w")
	tDirNotDir    = i18n.New("%s %s はフォルダではありません", "%s %s is not a folder")
	tDirRoot      = i18n.New("%sに / は使えません。%s", "%s cannot be /; %s")
	tDirHome      = i18n.New("%sに、ホームフォルダとその上のフォルダは使えません。%s", "%s cannot be the home folder or a folder above it; %s")
	tDirOwn       = i18n.New("%sに、asagao の設定・データのフォルダ (%s) は使えません", "%s cannot be in asagao's settings or data folder (%s)")
	tDirHidden    = i18n.New("%sに、. で始まるフォルダ (ほかの道具の設定のフォルダなど) とその中は使えません。%s", "%s cannot be a folder whose name starts with . (such as another tool's settings) or in one; %s")
	tDirLibrary   = i18n.New("%sに、~/Library とその中 (アプリの設定とデータ) は使えません。%s", "%s cannot be ~/Library or in it (the settings and data of apps); %s")
	tDirOwner     = i18n.New("%s %s: %w", "%s %s: %w")
	tDirGit       = i18n.New("%sに .git があります (ワークスペースの根のようです)。中のファイルを書き換えないよう、%s", "%s has .git in it (it looks like the root of a workspace). So that the files in it are not changed: %s")
	tMoved        = i18n.New("フォルダが、確かめたときのものではありません (動かされたか、置き換えられました)", "the folder is not the one checked (it was moved or replaced)")
	tOwnerUnknown = i18n.New("持ち主が分かりません", "its owner is not known")
	tNotMyDir     = i18n.New("自分のフォルダではありません", "it is not your folder")
	tOthersWrite  = i18n.New("ほかの人も書けるフォルダです (chmod go-w で外してください)", "others can write in the folder (take that away with chmod go-w)")
	tNotOnThisOS  = i18n.New("この OS では使えません", "not available on this OS")

	// AppendLine (Issue #190, design-file.md 6.1)
	tAppendNewline    = i18n.New("追記する行に改行が入っています", "the line to append has a newline in it")
	tAppendSymlink    = i18n.New("%s はシンボリックリンクです。リンク先に書かないよう、追記しません", "%s is a symbolic link: nothing is appended, so that what it points to is not written")
	tAppendRefused    = i18n.New("%s に追記しません: %w", "%s is not appended to: %w")
	tAppendNotRegular = i18n.New("ふつうのファイルではありません", "it is not a regular file")
	tAppendNotMine    = i18n.New("自分のファイルではありません", "it is not your file")
	tAppendOpen       = i18n.New("ほかの人も読み書きできます (chmod 600 で外してください)", "others can read or write it (take that away with chmod 600)")
	tAppendExec       = i18n.New("実行できるファイルです (スクリプトに追記しないよう、chmod 600 の記録だけのファイルを指定してください)", "it is executable (so that no script is appended to, give a file only for the record, chmod 600)")
	tAppendLinks      = i18n.New("ハードリンクでほかの名前があります", "it has other names (hard links)")
	tAppendBusy       = i18n.New("ほかのプロセスがファイルのロックを放しません", "another process keeps the file locked")
	tAppendShort      = i18n.New("%d / %d バイトしか書けませんでした", "only %d of %d bytes were written")
	tAppendDirName    = i18n.New("記録のフォルダ", "the folder of the file")
)

// phrase is a pair given as an argument of i18n.Errorf: being an error, it is written in
// the language the error is written in.
type phrase struct{ t i18n.Text }

func (p phrase) Error() string               { return p.t.In(i18n.Default()) }
func (p phrase) Localize(l i18n.Lang) string { return p.t.In(l) }
