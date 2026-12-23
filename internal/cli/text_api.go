package cli

import "github.com/amasok/asagao/internal/i18n"

// The errors of asagao api (api.go) (#184, design 3 章).
var (
	tAPINoRaw          = i18n.New("この Asana クライアントは直接の呼び出しに対応していません", "this Asana client cannot make direct calls")
	tAPIRedirect       = i18n.New("asana: %d リダイレクトはたどりません", "asana: a %d redirect is not followed")
	tAPIQuery          = i18n.New("クエリを読めません: %w", "cannot read the query: %w")
	tAPIResponse       = i18n.New("asana: 応答を読めません: %w", "asana: cannot read the response: %w")
	tAPIPaginateList   = i18n.New("--paginate は、data が配列の応答 (一覧) にだけ使えます", "--paginate works only on a response whose data is an array (a list)")
	tAPIOffsetTwice    = i18n.New("asana: 同じ offset が 2 回返ったので、ページをたどるのをやめました", "asana: the same offset came back twice, so the paging stopped")
	tAPIMethod         = i18n.New("メソッドは GET / POST / PUT / DELETE のどれかにしてください: %q", "the method is one of GET / POST / PUT / DELETE: %q")
	tAPIMethodOption   = i18n.New("クエリに opt_method と options は使えません。メソッドは -X で、ほかのオプションは opt_fields のように指定してください", "opt_method and options cannot be in the query; give the method with -X, and the other options as opt_fields and so on")
	tAPIPathNotURL     = i18n.New("%w (URL ではなくパスを渡してください)", "%w (give a path, not a URL)")
	tAPIPaginateGET    = i18n.New("--paginate は GET にだけ使えます", "--paginate works with GET only")
	tAPIKeyValue       = i18n.New("フィールドは key=value の形にしてください: %q", "write a field as key=value: %q")
	tAPINoBody         = i18n.New("%s には本文 (--input) を付けられません。-X POST か -X PUT を指定してください", "%s takes no body (--input); give -X POST or -X PUT")
	tAPIInputJSON      = i18n.New("--input の中身が JSON として読めません: %s", "the --input is not JSON: %s")
	tAPIInputRead      = i18n.New("--input を読めません: %w", "cannot read --input: %w")
	tAPINoFieldName    = i18n.New("フィールド名がありません: %q", "no field name: %q")
	tAPIBrackets       = i18n.New("フィールド名の [] の形が正しくありません: %q", "the [] of the field name is not right: %q")
	tAPIBracketsLast   = i18n.New("[] は最後にだけ書けます: %q", "[] can come only at the end: %q")
	tAPIArrayAndOther  = i18n.New("フィールド %q が、配列とそれ以外の両方で指定されています", "field %q is given both as an array and as something else")
	tAPIFieldTwice     = i18n.New("フィールド %q が 2 回指定されています", "field %q is given twice")
	tAPIObjectAndOther = i18n.New("フィールド %q が、オブジェクトとそれ以外の両方で指定されています", "field %q is given both as an object and as something else")
)
