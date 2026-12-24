package format

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/project"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// approvalFieldKinds are the kinds that change fields of what there is: said by the fields.
var approvalFieldKinds = map[outbox.Kind]bool{outbox.KindUpdateTask: true, outbox.KindUpdateProject: true,
	outbox.KindSetCustomField: true, outbox.KindGitHubSetField: true, outbox.KindMoveTask: true, outbox.KindSetParent: true}

var (
	tApproveCreateTask         = i18n.New("作成", "Create")
	tApproveDeleteTask         = i18n.New("削除", "Delete")
	tApproveDuplicateTask      = i18n.New("複製", "Duplicate")
	tApproveAddComment         = i18n.New("コメント", "Comment")
	tApproveUpdateStory        = i18n.New("コメントを直す", "Edit a comment")
	tApproveDeleteStory        = i18n.New("コメントを消す", "Delete a comment")
	tApproveUploadAttachment   = i18n.New("添付", "Attach")
	tApproveDeleteAttachment   = i18n.New("添付を消す", "Delete an attachment")
	tApproveAddTag             = i18n.New("タグを付ける", "Add the tag")
	tApproveRemoveTag          = i18n.New("タグを外す", "Remove the tag")
	tApproveUpdateTag          = i18n.New("タグを変える", "Change a tag")
	tApproveDeleteTag          = i18n.New("タグを消す", "Delete a tag")
	tApproveAddFollower        = i18n.New("コラボレーターを足す", "Add the collaborator")
	tApproveRemoveFollower     = i18n.New("コラボレーターを外す", "Remove the collaborator")
	tApproveAddProject         = i18n.New("プロジェクトに入れる", "Add to the project")
	tApproveRemoveProject      = i18n.New("プロジェクトから外す", "Remove from the project")
	tApproveAddDependency      = i18n.New("依存を足す", "Add the dependency")
	tApproveRemoveDependency   = i18n.New("依存を外す", "Remove the dependency")
	tApproveCreateSection      = i18n.New("セクションを作る", "Create a section")
	tApproveRenameSection      = i18n.New("セクションの名前", "Rename a section")
	tApproveDeleteSection      = i18n.New("セクションを消す", "Delete a section")
	tApproveMoveMySection      = i18n.New("マイタスクの中で移す", "Move in My Tasks")
	tApproveMarkNotification   = i18n.New("通知の印", "Mark a notification")
	tApproveCreateStatus       = i18n.New("ステータスの更新", "Status update")
	tApproveUpdateProjectBrief = i18n.New("プロジェクトの概要", "Project brief")
	tApproveAddTimeEntry       = i18n.New("作業時間を足す", "Add time")
	tApproveUpdateTimeEntry    = i18n.New("作業時間を直す", "Edit time")
	tApproveDeleteTimeEntry    = i18n.New("作業時間を消す", "Delete time")
	tApproveCreateEnumOption   = i18n.New("選択肢を作る", "Create an option")
	tApproveAddFieldSetting    = i18n.New("フィールドを足す", "Add a field")
	tApproveRemoveFieldSetting = i18n.New("フィールドを外す", "Remove a field")
	tApproveGitHubAddComment   = i18n.New("GitHub にコメント", "Comment on GitHub")
	tApproveGitHubCreateDraft  = i18n.New("GitHub に下書きを作る", "Create a draft on GitHub")
	tApproveGitHubCreateIssue  = i18n.New("GitHub に Issue を作る", "Create an issue on GitHub")
	tApproveGitHubAddToProject = i18n.New("GitHub の Projects に入れる", "Add to a GitHub project")

	tApproveSection  = i18n.New("セクション", "Section")
	tApproveParent   = i18n.New("親タスク", "Parent")
	tApproveAssignee = i18n.New("担当者を変える", "Change the assignee")
	tApproveDelete   = i18n.New("消す", "delete")
)

// approvalKinds name what the other kinds do.
var approvalKinds = map[outbox.Kind]i18n.Text{
	outbox.KindCreateTask:         tApproveCreateTask,
	outbox.KindDeleteTask:         tApproveDeleteTask,
	outbox.KindDuplicateTask:      tApproveDuplicateTask,
	outbox.KindAddComment:         tApproveAddComment,
	outbox.KindUpdateStory:        tApproveUpdateStory,
	outbox.KindDeleteStory:        tApproveDeleteStory,
	outbox.KindUploadAttachment:   tApproveUploadAttachment,
	outbox.KindDeleteAttachment:   tApproveDeleteAttachment,
	outbox.KindAddTag:             tApproveAddTag,
	outbox.KindRemoveTag:          tApproveRemoveTag,
	outbox.KindUpdateTag:          tApproveUpdateTag,
	outbox.KindDeleteTag:          tApproveDeleteTag,
	outbox.KindAddFollower:        tApproveAddFollower,
	outbox.KindRemoveFollower:     tApproveRemoveFollower,
	outbox.KindAddProject:         tApproveAddProject,
	outbox.KindRemoveProject:      tApproveRemoveProject,
	outbox.KindAddDependency:      tApproveAddDependency,
	outbox.KindRemoveDependency:   tApproveRemoveDependency,
	outbox.KindCreateSection:      tApproveCreateSection,
	outbox.KindInsertSection:      tApproveCreateSection,
	outbox.KindRenameSection:      tApproveRenameSection,
	outbox.KindDeleteSection:      tApproveDeleteSection,
	outbox.KindMoveMySection:      tApproveMoveMySection,
	outbox.KindMarkNotification:   tApproveMarkNotification,
	outbox.KindCreateStatus:       tApproveCreateStatus,
	outbox.KindUpdateProjectBrief: tApproveUpdateProjectBrief,
	outbox.KindAddTimeEntry:       tApproveAddTimeEntry,
	outbox.KindUpdateTimeEntry:    tApproveUpdateTimeEntry,
	outbox.KindDeleteTimeEntry:    tApproveDeleteTimeEntry,
	outbox.KindCreateEnumOption:   tApproveCreateEnumOption,
	outbox.KindAddFieldSetting:    tApproveAddFieldSetting,
	outbox.KindRemoveFieldSetting: tApproveRemoveFieldSetting,
	outbox.KindGitHubAddComment:   tApproveGitHubAddComment,
	outbox.KindGitHubCreateDraft:  tApproveGitHubCreateDraft,
	outbox.KindGitHubCreateIssue:  tApproveGitHubCreateIssue,
	outbox.KindGitHubAddToProject: tApproveGitHubAddToProject,
}

// ApprovalChange says in l what entry c of an approval changes, without naming what it is
// about: 「期日 12/25 → 12/27」, 「添付: report.txt」. "" for a change of fields that does not
// give them.
func ApprovalChange(l i18n.Lang, c readmodel.ApprovalChange) string {
	kind := outbox.Kind(c.Op)
	var parts []string
	if approvalFieldKinds[kind] {
		for _, f := range c.Fields {
			parts = append(parts, approvalField(l, kind, f))
		}
		return strings.Join(parts, ", ")
	}
	name := c.Op
	if t, ok := approvalKinds[kind]; ok {
		name = t.In(l)
	}
	for _, f := range c.Fields {
		switch {
		case kind == outbox.KindCreateTask && f.Name != "name": // (its name tells it apart)
		case kind == outbox.KindUpdateProjectBrief && f.Name == "delete":
			parts = append(parts, tApproveDelete.In(l))
		case f.After == nil && f.Before != nil: // what is taken off
			parts = append(parts, approvalValue(l, *f.Before))
		default:
			parts = append(parts, approvalValue(l, f.After))
		}
	}
	if len(parts) == 0 {
		return name
	}
	return name + ": " + strings.Join(parts, ", ")
}

func approvalField(l i18n.Lang, kind outbox.Kind, f readmodel.ApprovalChangeField) string {
	label := f.Name // a custom field's is the user's own word
	switch kind {
	case outbox.KindUpdateTask:
		if f.Name == "assignee" { // (its values are gids: no list has the names)
			return tApproveAssignee.In(l)
		}
		label = cmp.Or(FieldLabel(l, f.Name), f.Name)
	case outbox.KindUpdateProject:
		label = cmp.Or(project.FieldLabel(l, f.Name), f.Name)
	case outbox.KindMoveTask:
		label = tApproveSection.In(l)
	case outbox.KindSetParent:
		label = tApproveParent.In(l)
	}
	s := label + " "
	if f.Before != nil && *f.Before != nil {
		s += approvalValue(l, *f.Before) + " "
	}
	if len(f.Append) > 0 {
		return s + "+ " + strings.Join(f.Append, " ")
	}
	return s + "→ " + approvalValue(l, f.After)
}

func approvalValue(l i18n.Lang, v any) string {
	switch v := v.(type) {
	case nil:
		return FieldValueShown(l, "", 0)
	case float64: // (not 1e+06)
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}
