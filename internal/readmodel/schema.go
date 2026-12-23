package readmodel

import "github.com/amasok/asagao/internal/i18n"

var (
	tNewerSchema = i18n.New("保存したデータが、この asagao より新しい版で作られています。asagao を最新の版に更新してください", "the local store was made by a newer version of asagao; update asagao to the latest version")
	tOlderSchema = i18n.New("保存したデータが、この asagao より古い版のままです。asagao を 1 度起動すると新しくなります", "the local store is still of an older version; start asagao once to bring it up to date")
)

// ErrNewerSchema reports that the local store uses a newer schema version than this build
// supports; ErrOlderSchema that it uses an older one, where it is not migrated (opened to
// read only, Issue #367).
var (
	ErrNewerSchema = i18n.Errorf(tNewerSchema)
	ErrOlderSchema = i18n.Errorf(tOlderSchema)
)
