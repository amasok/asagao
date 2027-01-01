package model

import "github.com/amasok/asagao/internal/i18n"

// The error of a path `asagao api` refuses, and Asana's error with a hint, in both
// languages (Issue #184).
var tWithHint = i18n.New("asana: %d %s（%s）", "asana: %d %s (%s)")

var tRedirect = i18n.New("asana: Asana の API が別の URL への転送を返したので、追わずに止めました。ネットワーク (プロキシなど) を確かめてください", "asana: the API answered with a redirect, which is not followed; check the network (a proxy)")

// ErrRedirect is a redirect in place of an answer of Asana's API: not followed, as the
// token would go with it.
var ErrRedirect = i18n.Errorf(tRedirect)

var tTooLarge = i18n.New("asana: 応答が大きすぎるので読みませんでした", "asana: the response is too large to read")

// ErrTooLarge is a response longer than the client reads; nothing of it was used.
var ErrTooLarge = i18n.Errorf(tTooLarge)

var tAnswerCut = i18n.New("asana: 応答が途中で切れました", "asana: the answer was cut short")

// ErrAnswerCut is an answer whose connection went before its end (not one that stopped
// coming): Asana was reached, and may have done what was asked.
var ErrAnswerCut = i18n.Errorf(tAnswerCut)

var tRawPath = i18n.New("asana: パスは Asana の API の中を指す \"/\" で始まる形にしてください (例: /users/me)", "asana: give a path inside Asana's API, starting with \"/\" (such as /users/me)")
