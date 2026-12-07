package auth

import "github.com/amasok/asagao/internal/i18n"

// The errors of moving a login between token stores, in both languages (Issue #184).
var (
	tMoveSame   = i18n.New("移行元と移行先が同じです (%s)", "the store moved from and to is the same (%s)")
	tMoveLoad   = i18n.New("%s からの読み込み: %w", "reading from %s: %w")
	tMoveSave   = i18n.New("%s への保存: %w", "saving to %s: %w")
	tMoveDelete = i18n.New("%s からの削除: %w", "deleting from %s: %w")
)
