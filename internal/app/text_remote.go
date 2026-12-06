package app

import "github.com/amasok/asagao/internal/i18n"

// The warnings the Remote adds to a place's sync, in both languages (Issue #184).
var tLinksUnchecked = i18n.New("PR の参照の一部を Asana で確かめられませんでした (次の同期でもう一度確かめます)", "some of the references to PRs could not be checked in Asana (checked again at the next sync)")
