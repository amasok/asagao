package model

import "github.com/amasok/asagao/internal/i18n"

// The error of a path `asagao api` refuses, and Asana's error with a hint, in both
// languages (Issue #184).
var tWithHint = i18n.New("asana: %d %s（%s）", "asana: %d %s (%s)")

var tRawPath = i18n.New("asana: パスは Asana の API の中を指す \"/\" で始まる形にしてください (例: /users/me)", "asana: give a path inside Asana's API, starting with \"/\" (such as /users/me)")
