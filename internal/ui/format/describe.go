package format

import (
	"strings"

	"github.com/amasok/asagao/internal/domain/outbox"
	"github.com/amasok/asagao/internal/domain/project"
	"github.com/amasok/asagao/internal/domain/task"
	"github.com/amasok/asagao/internal/domain/timetrack"
	"github.com/amasok/asagao/internal/i18n"
	"github.com/amasok/asagao/internal/readmodel"
)

// describers say in a few words, in a language, what an outbox entry of each kind changes
// (see DescribeChange). Every kind has one (TestEveryKindIsDescribed). Each reads the
// entry's payload as its kind's struct, as far as it reads (outbox.BestEffortPayload): an
// entry this version cannot send is still described.
var describers = map[outbox.Kind]func(l i18n.Lang, op outbox.Op) string{}

// describe sets the describer of kind k, whose payload struct is P.
func describe[P any](k outbox.Kind, f func(l i18n.Lang, op outbox.Op, p P) string) {
	outbox.CheckPayloadType[P](k)
	describers[k] = func(l i18n.Lang, op outbox.Op) string {
		p, _ := outbox.BestEffortPayload[P](op)
		return f(l, op, p)
	}
}

func init() {
	describe(outbox.KindCreateTask, func(l i18n.Lang, _ outbox.Op, p outbox.CreateTask) string {
		if p.Parent != "" {
			return tDescCreateSubtask.F(l, p.Name)
		}
		return tDescCreateTask.F(l, p.Name)
	})
	describe(outbox.KindDuplicateTask, func(l i18n.Lang, _ outbox.Op, p outbox.DuplicateTask) string {
		return tDescDuplicate.F(l, p.Name)
	})
	describe(outbox.KindAddComment, func(l i18n.Lang, _ outbox.Op, p outbox.AddComment) string {
		return tDescComment.F(l, clip(p.Text, 40))
	})
	describe(outbox.KindMoveTask, func(l i18n.Lang, _ outbox.Op, p outbox.MoveTask) string {
		if p.InsertBefore != "" || p.InsertAfter != "" {
			return tDescMoveOrdered.F(l, p.SectionName)
		}
		return tDescMove.F(l, p.SectionName)
	})
	describe(outbox.KindDeleteTask, func(l i18n.Lang, _ outbox.Op, _ outbox.DeleteTask) string {
		return tDescDeleteTask.In(l)
	})
	describe(outbox.KindSetParent, func(l i18n.Lang, _ outbox.Op, p outbox.SetParent) string {
		if p.Parent == "" {
			return tDescUnparent.In(l)
		}
		return tDescSetParent.F(l, p.ParentName)
	})
	describe(outbox.KindAddTag, func(l i18n.Lang, _ outbox.Op, p outbox.AddTag) string {
		return tDescAddTag.F(l, p.TagName)
	})
	describe(outbox.KindRemoveTag, func(l i18n.Lang, _ outbox.Op, p outbox.RemoveTag) string {
		if p.TagName != "" {
			return tDescRemoveTag.F(l, p.TagName)
		}
		return tDescRemoveTagAny.In(l)
	})
	describe(outbox.KindAddFollower, func(l i18n.Lang, _ outbox.Op, p outbox.Follower) string {
		return tDescAddFollower.F(l, p.UserName)
	})
	describe(outbox.KindRemoveFollower, func(l i18n.Lang, _ outbox.Op, p outbox.Follower) string {
		return tDescRemoveFollower.F(l, p.UserName)
	})
	describe(outbox.KindAddProject, func(l i18n.Lang, _ outbox.Op, p outbox.ProjectMembership) string {
		return tDescAddProject.F(l, p.ProjectName)
	})
	describe(outbox.KindRemoveProject, func(l i18n.Lang, _ outbox.Op, p outbox.ProjectMembership) string {
		return tDescRemoveProject.F(l, p.ProjectName)
	})
	describe(outbox.KindUploadAttachment, func(l i18n.Lang, _ outbox.Op, p outbox.UploadAttachment) string {
		return tDescAttach.F(l, p.Name)
	})
	describe(outbox.KindUpdateStory, func(l i18n.Lang, _ outbox.Op, p outbox.UpdateStory) string {
		return tDescEditComment.F(l, clip(p.Text, 40))
	})
	describe(outbox.KindDeleteStory, func(l i18n.Lang, _ outbox.Op, p outbox.DeleteStory) string {
		return tDescDeleteComment.F(l, clip(p.Text, 40))
	})
	describe(outbox.KindDeleteAttachment, func(l i18n.Lang, _ outbox.Op, p outbox.DeleteAttachment) string {
		return tDescDeleteAttach.F(l, p.Name)
	})
	describe(outbox.KindAddTimeEntry, func(l i18n.Lang, _ outbox.Op, p outbox.TimeEntry) string {
		return tDescAddTime.F(l, timetrack.Format(p.DurationMinutes), p.EnteredOn)
	})
	describe(outbox.KindUpdateTimeEntry, func(l i18n.Lang, _ outbox.Op, p outbox.TimeEntry) string {
		return tDescUpdateTime.F(l, timetrack.Format(p.DurationMinutes), p.EnteredOn)
	})
	describe(outbox.KindDeleteTimeEntry, func(l i18n.Lang, _ outbox.Op, p outbox.TimeEntry) string {
		return tDescDeleteTime.F(l, timetrack.Format(p.DurationMinutes), p.EnteredOn)
	})
	describe(outbox.KindAddDependency, func(l i18n.Lang, _ outbox.Op, p outbox.Dependency) string {
		return tDescAddDependency.F(l, dependencyName(p))
	})
	describe(outbox.KindRemoveDependency, func(l i18n.Lang, _ outbox.Op, p outbox.Dependency) string {
		return tDescRemoveDep.F(l, dependencyName(p))
	})
	describe(outbox.KindSetCustomField, func(l i18n.Lang, _ outbox.Op, p outbox.SetCustomField) string {
		if p.Value == nil {
			return tDescClearField.F(l, p.FieldName)
		}
		return tDescSetField.F(l, p.FieldName, clip(OneLineValue(p.Display), 40))
	})
	describe(outbox.KindCreateStatus, func(l i18n.Lang, _ outbox.Op, p outbox.CreateStatus) string {
		if p.Title == "" {
			return tDescStatusOf.F(l, StatusLabel(l, p.StatusType))
		}
		return tDescStatus.F(l, p.Title)
	})
	describe(outbox.KindMarkNotification, func(l i18n.Lang, _ outbox.Op, p outbox.MarkNotification) string {
		if p.Read {
			return tDescMarkRead.In(l)
		}
		return tDescMarkUnread.In(l)
	})
	describe(outbox.KindCreateSection, func(l i18n.Lang, _ outbox.Op, p outbox.CreateSection) string {
		return tDescCreateSection.F(l, p.Name)
	})
	describe(outbox.KindDeleteSection, func(l i18n.Lang, _ outbox.Op, p outbox.DeleteSection) string {
		return tDescDeleteSection.F(l, p.Name)
	})
	describe(outbox.KindInsertSection, func(l i18n.Lang, _ outbox.Op, p outbox.InsertSection) string {
		return tDescInsertSection.F(l, p.Name)
	})
	describe(outbox.KindUpdateTag, func(l i18n.Lang, op outbox.Op, p outbox.UpdateTag) string {
		old, _ := op.Base["name"].(string)
		if old == "" {
			old = outbox.Str(p.Name)
		}
		var parts []string
		if p.Name != nil {
			parts = append(parts, tDescRename.F(l, *p.Name))
		}
		if p.Color != nil {
			v := *p.Color
			if v == "" {
				v = tDescColorNone.In(l)
			}
			parts = append(parts, tDescColor.F(l, v))
		}
		return tDescUpdateTag.F(l, old, strings.Join(parts, tDescList.In(l)))
	})
	describe(outbox.KindDeleteTag, func(l i18n.Lang, _ outbox.Op, p outbox.DeleteTag) string {
		return tDescDeleteTag.F(l, p.Name)
	})
	describe(outbox.KindMoveMySection, func(l i18n.Lang, _ outbox.Op, p outbox.MoveMySection) string {
		return tDescMyTasksMove.F(l, p.SectionName)
	})
	describe(outbox.KindCreateEnumOption, func(l i18n.Lang, _ outbox.Op, p outbox.CreateEnumOption) string {
		return tDescAddOption.F(l, p.FieldName, p.Name)
	})
	describe(outbox.KindAddFieldSetting, func(l i18n.Lang, _ outbox.Op, p outbox.FieldSetting) string {
		return tDescAddFieldSetting.F(l, p.FieldName)
	})
	describe(outbox.KindRemoveFieldSetting, func(l i18n.Lang, _ outbox.Op, p outbox.FieldSetting) string {
		return tDescRemoveFieldSet.F(l, p.FieldName)
	})
	describe(outbox.KindUpdateProjectBrief, func(l i18n.Lang, op outbox.Op, p outbox.UpdateProjectBrief) string {
		if p.Delete {
			return tDescDeleteBrief.In(l)
		}
		if state, _ := op.Base["state"].(string); state != readmodel.BriefAvailable {
			return tDescCreateBrief.F(l, clip(outbox.Str(p.Title), 40))
		}
		if p.Title == nil { // the body only
			return tDescBriefBody.In(l)
		}
		return tDescUpdateBrief.F(l, clip(*p.Title, 40))
	})
	describe(outbox.KindUpdateProject, func(l i18n.Lang, _ outbox.Op, p outbox.UpdateProject) string {
		var parts []string
		for _, f := range []struct {
			key string
			v   *string
		}{{"notes", p.Notes}, {"html_notes", p.HTMLNotes}, {"owner", p.Owner}, {"start_on", p.StartOn}, {"due_on", p.DueOn}, {"color", p.Color}} {
			if f.v == nil {
				continue
			}
			k, v := f.key, *f.v
			label := project.FieldLabel(l, k)
			if l == i18n.En {
				label = strings.ToLower(label)
			}
			switch {
			case k == "html_notes":
				if p.Notes == nil {
					parts = append(parts, tDescNotesChanged.In(l))
				}
			case k == "notes", k == "owner" && v != "":
				parts = append(parts, tDescFieldChanged.F(l, label))
			case v == "":
				parts = append(parts, tDescFieldRemoved.F(l, label))
			default:
				parts = append(parts, tDescFieldSetTo.F(l, label, v))
			}
		}
		return tDescUpdateProject.F(l, strings.Join(parts, tDescList.In(l)))
	})
	describe(outbox.KindRenameSection, func(l i18n.Lang, op outbox.Op, p outbox.RenameSection) string {
		if old, _ := op.Base["name"].(string); old != "" {
			return tDescRenameSectionOf.F(l, old, p.Name)
		}
		return tDescRenameSection.F(l, p.Name)
	})
	describe(outbox.KindUpdateTask, func(l i18n.Lang, _ outbox.Op, p outbox.UpdateTask) string {
		var parts []string
		if p.Name != nil {
			parts = append(parts, tDescRename.F(l, *p.Name))
		}
		if p.Completed != nil {
			if *p.Completed {
				parts = append(parts, tDescComplete.In(l))
			} else {
				parts = append(parts, tDescReopen.In(l))
			}
		}
		if p.StartOn != nil {
			if *p.StartOn == "" {
				parts = append(parts, tDescRemoveStart.In(l))
			} else {
				parts = append(parts, tDescSetStart.F(l, *p.StartOn))
			}
		}
		if p.DueOn != nil {
			if *p.DueOn == "" {
				parts = append(parts, tDescRemoveDue.In(l))
			} else {
				parts = append(parts, tDescSetDue.F(l, *p.DueOn))
			}
		}
		if p.Assignee != nil {
			if *p.Assignee == "" {
				parts = append(parts, tDescUnassign.In(l))
			} else {
				parts = append(parts, tDescReassign.In(l))
			}
		}
		if p.Notes != nil {
			parts = append(parts, tDescNotesChanged.In(l))
		}
		if p.Liked != nil {
			if *p.Liked {
				parts = append(parts, tDescLike.In(l))
			} else {
				parts = append(parts, tDescUnlike.In(l))
			}
		}
		if v := p.ResourceSubtype; v != nil && (p.CustomType == nil || *v != task.SubtypeCustom) { // else said by custom_type
			parts = append(parts, tDescSetSubtype.F(l, task.SubtypeLabel(l, *v)))
		}
		if p.ApprovalStatus != nil {
			parts = append(parts, tDescSetApproval.F(l, task.ApprovalLabel(l, *p.ApprovalStatus)))
		}
		if p.CustomType != nil {
			parts = append(parts, tDescSetCustomType.In(l))
		}
		if p.CustomTypeStatusOption != nil {
			parts = append(parts, tDescSetCTStatus.In(l))
		}
		if len(parts) == 0 && p.HTMLNotes != nil {
			parts = append(parts, tDescNotesChanged.In(l))
		}
		return capitalize(l, strings.Join(parts, tDescList.In(l)))
	})
}

// capitalize makes an English description begin with a capital letter (its parts are
// lowercase so that they can be joined).
func capitalize(l i18n.Lang, s string) string {
	if l != i18n.En || s == "" || s[0] < 'a' || s[0] > 'z' {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func describeChange(l i18n.Lang, op outbox.Op) string {
	if d, ok := describers[op.Kind]; ok {
		return d(l, op)
	}
	return string(op.Kind) // an entry of a newer version
}
