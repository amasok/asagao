package tui

import (
	"go/ast"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	tea "charm.land/bubbletea/v2"
)

// Issue #385: what a message brings to the screens is put on one line by namesOnLine, or by
// what draws it. These tests find the fields by themselves: a field added to what is read, or
// a message added, fails until it is one or the other.

// broken is the value the tests give every string: a name that makes a row of its own.
const broken = "a\n" + brokenLine

// settable is v, a field of an addressable struct, to be read and set though not exported.
func settable(v reflect.Value) reflect.Value {
	return reflect.NewAt(v.Type(), unsafe.Pointer(v.UnsafeAddr())).Elem()
}

// fillBroken gives every string in v the value broken: one element in each slice and map, a
// value behind each pointer. A type inside itself is filled once more, not for ever.
func fillBroken(v reflect.Value, in []reflect.Type) {
	n := 0
	for _, t := range in {
		if t == v.Type() {
			n++
		}
	}
	if n > 1 || v.Type() == reflect.TypeFor[time.Time]() {
		return
	}
	switch v.Kind() {
	case reflect.String:
		v.SetString(broken)
	case reflect.Pointer:
		p := reflect.New(v.Type().Elem())
		fillBroken(p.Elem(), in)
		v.Set(p)
	case reflect.Slice:
		s := reflect.MakeSlice(v.Type(), 1, 1)
		fillBroken(s.Index(0), in)
		v.Set(s)
	case reflect.Array:
		for i := range v.Len() {
			fillBroken(v.Index(i), in)
		}
	case reflect.Map:
		k, e := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		if k.Kind() == reflect.String {
			k.SetString("key") // (the keys are IDs)
		}
		fillBroken(e, in)
		m := reflect.MakeMap(v.Type())
		m.SetMapIndex(k, e)
		v.Set(m)
	case reflect.Struct:
		in = append(slices.Clone(in), v.Type())
		for i := range v.NumField() {
			fillBroken(settable(v.Field(i)), in)
		}
	}
}

// brokenFields calls found for every string left broken in v, with its path from the message
// (Stories[].CreatedBy.Name) and the field of the type it is in (UserRef.Name).
func brokenFields(v reflect.Value, path, field string, found func(path, field string)) {
	switch v.Kind() {
	case reflect.String:
		if strings.ContainsAny(v.String(), "\r\n") {
			found(path, field)
		}
	case reflect.Pointer:
		if !v.IsNil() {
			brokenFields(v.Elem(), path, field, found)
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			brokenFields(v.Index(i), path+"[]", field, found)
		}
	case reflect.Map:
		for _, k := range v.MapKeys() {
			brokenFields(v.MapIndex(k), path+"[]", field, found)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			f := v.Type().Field(i)
			brokenFields(v.Field(i), strings.TrimPrefix(path+"."+f.Name, "."), v.Type().Name()+"."+f.Name, found)
		}
	}
}

// leftBroken are the fields namesOnLine leaves broken in a message like msg, all of whose
// strings were: the field of each path.
func leftBroken(msg tea.Msg) map[string]string {
	v := reflect.New(reflect.TypeOf(msg)).Elem()
	fillBroken(v, nil)
	out := map[string]string{}
	brokenFields(reflect.ValueOf(namesOnLine(v.Interface())), "", "", func(path, field string) { out[path] = field })
	return out
}

// notNames are the strings of the messages of lined that stay as they are read: what may have
// several lines (texts, values), and what is no name of anyone's choosing (IDs, times, kinds,
// colors, addresses, GitHub's logins and repositories, who wrote with asagao).
var notNames = map[string]string{
	"AttachmentView":        "CreatedAt GID Host LocalPath ViewURL",
	"AwaitingField":         "ApprovalID Display",
	"AwaitingReply":         "At By ChangedAt Comment TaskGID Text WaivedAt",
	"Comment":               "Author AuthorAssociation Body",
	"CustomFieldView":       "Color Display GID Type",
	"CustomTypeRef":         "GID",
	"CustomTypeStatusView":  "Color GID",
	"CustomTypeView":        "GID",
	"DependencyView":        "GID LocalAssignee ResourceSubtype SentTo",
	"DeskActivity":          "Action ApprovalID ApprovalKind At By CommentGID Lane LocalProjectGIDs ProjectGID ProjectGIDs SentTo TargetGID",
	"DeskAnchorSummary":     "LastAt LastBy LastText TaskGID", // (LastText: a comment, cut to a line where it is drawn)
	"DeskAnchored":          "TaskGID",
	"DeskCommentRow":        "ChangedAt CreatedAt CreatedBy GID MaybeInAsanaSince ReplyWaivedAt ReturnedAt SentAt SentBy SentTo SourceBy TaskGID TextMD",
	"EnumOptionView":        "Color GID",
	"GitHubFieldInfo":       "Type",
	"GitHubFieldValue":      "Color End FieldID ID OptionID Start Type Value",
	"GitHubItem":            "Assignees Author AuthorAssociation FetchedAt Repo State StateReason Type",
	"GitHubItemDetails":     "Body DetailsFetchedAt",
	"GitHubIterationChoice": "End ID Start",
	"GitHubLinkedPull":      "ID Repo State URL",
	"GitHubOptionChoice":    "ID",
	"GitHubProjectInfo":     "CompleteAt FetchedAt Missing Owner Spec URL",
	"GitHubProjectRef":      "ID Owner OwnerKind Spec",
	"GitHubView":            "Error",
	"GroupField":            "GID",
	"InboxState":            "Error Status",
	"LocalProjectRef":       "GID SectionGID",
	"MembershipView":        "ProjectGID SectionGID",
	"Notification":          "ActorGID CreatedAt GID Subtype TargetGID TargetType Text WorkspaceGID",
	"PRFieldMismatch":       "Field OnlyInField OnlyLinked",
	"ProjectView":           "ChangedAt ChangedBy CreatedBy GID PermalinkURL Status TeamGID WorkspaceGID",
	"PullDetail":            "DetailsFetchedAt Tasks",
	"PullSummary":           "Actor Author AuthorAssociation Branch CI FetchedAt ID Link Repo ReviewDecision State Task URL UpdatedAt Viewer",
	"Reaction":              "EmojiBase Variant",
	"Request":               "Login Team",
	"Review":                "Author AuthorAssociation State",
	"ReviewBody":            "Author AuthorAssociation Body State",
	"SectionView":           "GID",
	"Segment":               "Text",
	"StoryView":             "CreatedAt GID HTMLText ResourceSubtype SourceBy Text Type",
	"TaskDetail":            "CreatedAt DetailsFetchedAt HTMLNotes Notes",
	"TaskLink":              "ProjectGID SectionGID",
	"TaskRef":               "GID",
	"TaskSummary": `ApprovalStatus AwaitingReplyAt AwaitingReplyBy ChangedAt ChangedBy CompletedAt CreatedBy DueAt DueOn GID
		LocalAssignee LocalAssigneeAt LocalAssigneeBy ModifiedAt ParentGID PermalinkURL ResourceSubtype SendingTo StartOn TagColors`,
	"Thread":          "Path",
	"UserRef":         "GID",
	"cardChoice":      "items",
	"cardFieldsKnown": "defaults ids project",
	"detailLoadedMsg": "gid me movedTo",
	"groupFieldsMsg":  "project",
	"row":             "actProject color key",
	"tasksLoadedMsg":  "cardFieldsFor dest scope",
}

// drawnNames are the names the other messages bring as they were read (what is edited and
// sent is compared with it): what draws one puts it on one line itself (lineName, one,
// desk.OneLine), and the frames and the footer let none become two lines (flat). Before a
// field is added here, look at what draws it.
var drawnNames = map[string]string{
	"AgentChatSummary": "TargetName", "AgentDeps": "Name", "ApplyInput": "Names", "ApprovalItem": "ScopeName",
	"ApprovalLocalDep": "Name", "ApprovalOutside": "Name", "ApprovalRefNames": "People", "AttachmentView": "Name", "CardFieldChoice": "Name",
	"Comment": "Author", "CommentSendPreview": "Author TaskName", "CustomFieldView": "Name", "CustomTypeRef": "Name",
	"CustomTypeStatusView": "Name", "CustomTypeView": "Name", "DeletePlan": "Name", "DependencyView": "Name",
	"DeskActivity": "Name", "DeskAnchorRow": "Name", "DeskAnchored": "Name", "DeskDroppedField": "TaskName",
	"DeskLinkRow": "Name SectionName", "DeskPreviewDep": "Name", "DeskPreviewTask": "Name", "DeskProjectRow": "Name",
	"DeskSectionRow": "Name", "DeskSubtaskProject": "ProjectName TaskName", "DeskTaskRow": "Name", "Discard": "TaskName",
	"EditOption": "Name", "EnumOptionView": "Name", "ExplainDeps": "Name", "FieldOption": "FieldName", "GitHubFieldInfo": "Name",
	"GitHubFieldValue": "Name", "GitHubItem": "Author Labels", "GitHubIterationChoice": "Title", "GitHubLinkedPull": "Title",
	"GitHubOptionChoice": "Name", "GitHubProjectRef": "Title", "GitHubSendPreview": "ProjectTitle Title",
	"GoalSupport": "Name", "GoalView": "Name TeamName", "GroupField": "Name", "LocalProjectRef": "Name SectionName",
	"MembershipView": "ProjectName SectionName", "Op": "TaskName", "PortfolioItem": "Name", "PortfolioView": "Name",
	"ProjectBrief": "Title", "ProjectFieldView": "Name", "ProjectOverview": "Name TeamName", "ProjectTemplate": "Name",
	"ProjectView": "Name TeamName", "Proposal": "Name", "ProposalMade": "Name", "ProposalState": "PlaceName",
	"QuickAddResult": "CustomTypeName Name", "Ref": "Name", "Request": "TargetName", "SavedSearch": "Name Tags",
	"SavedView": "Name Tags", "SectionView": "Name", "SkippedProject": "Name", "StatusBrief": "Title",
	"StatusUpdateView": "Author Title", "TagCount": "Name", "TagRef": "Name", "TaskLink": "SectionName",
	"TaskRef": "Name", "TaskSummary": "Name ParentName ProjectName Tags", "TaskTemplate": "Name", "TeamView": "Name",
	"TemplateDate": "Name", "TimePeriodView": "DisplayName", "UserRef": "Name", "WarnWord": "Name",
	"approvalPreparedMsg": "people", "approvalView": "people", "apvEdit": "fieldNames labels",
	"askTarget": "markedName projectName taskName", "briefDoc": "Title", "bulkDelete": "name",
	"deskChoice": "localName projectName sectionName teamName", "deskGitHubChoice": "projectName", "fieldChange": "label",
	"fieldFilter": "fieldName", "groupBySetMsg": "label", "linkAskMsg": "name", "missingValues": "tags", "namedGID": "name",
	"overviewGroup": "name", "promptState": "title", "remoteEventMsg": "name", "taskDoc": "Name",
	"taskName": "name", "teamChoiceMsg": "name", "viewSavedMsg": "name", "waitingAgent": "names",
	"writeState": "parentName sectionName",
}

// drawnMsgs are the messages, not in lined, that bring names (drawnNames).
var drawnMsgs = strings.Fields(`
	activitySideMsg actLoadedMsg addPreviewMsg agentsReadMsg anchorDeleteAskMsg anchorLoadedMsg
	approvalDiscardPreviewMsg approvalPreparedMsg approvalsLoadedMsg apvExcludeMsg apvOptionsMsg askDoneMsg
	assigneeFilterMsg briefEditDoneMsg briefEditReadyMsg bulkDeleteMsg bulkFollowersMsg bulkTagsMsg bulkUsersMsg
	cardFieldsMsg commentPeopleMsg commentSendAskMsg completedFetchedMsg deletePlanMsg depCandidatesMsg
	deskCopyAskMsg deskDeleteAskMsg deskGitHubChoicesMsg deskGitHubPreviewMsg deskPreviewMsg deskRestoreAskMsg
	deskTargetMsg deskTeamsMsg deskUndoAskMsg editDoneMsg editFieldsMsg editReadyMsg fieldPickerMsg fieldSetMsg
	fieldsOfMsg filterLoadedMsg followersMsg githubFieldsMsg githubPushedMsg goalDetailMsg goalListMsg
	groupBySetMsg linkAskMsg linkProjectsMsg localProjectsMsg membersMsg outboxLoadedMsg overviewLoadedMsg
	overviewReadMsg parentCandidatesMsg projectFieldSetMsg projectFieldsMsg projectTemplatesMsg
	proposalsAppliedMsg relationToggledMsg remoteEventMsg requestMadeMsg savedSearchesLoadedMsg sendEditedMsg
	startTaskReadMsg statusesLoadedMsg syncDoneMsg tagsLoadedMsg tagsManageMsg tagToggledMsg taskTagsMsg
	taskTemplatesMsg teamChoiceMsg timeEntriesMsg timeWrittenMsg unsentCancelMsg unsentEditorMsg unsentOptionsMsg
	unsentReplacedMsg unsentSentMsg usersLoadedMsg viewSavedMsg viewsLoadedMsg waitingLoadedMsg wkDoneMsg
	wkInterruptedMsg wkLoadedMsg wkReceivedMsg wkStartedMsg writeEditorDoneMsg writeEditorReadyMsg`)

// typeFields are the "Type.Field" of a table of the fields of each type.
func typeFields(table map[string]string) map[string]bool {
	out := map[string]bool{}
	for typ, fields := range table {
		for _, f := range strings.Fields(fields) {
			out[typ+"."+f] = true
		}
	}
	return out
}

// unused are the keys of table that are not in used, sorted.
func unused(table, used map[string]bool) []string {
	var out []string
	for k := range table {
		if !used[k] {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

// Every string of what is read for the sidebar, the list, the calendar and the detail is on
// one line once namesOnLine had it, but those listed as no name.
func TestEveryNameReadIsPutOnOneLine(t *testing.T) {
	t.Parallel()
	known, used := typeFields(notNames), map[string]bool{}
	for _, msg := range lined {
		left := leftBroken(msg)
		for _, path := range slices.Sorted(maps.Keys(left)) {
			used[left[path]] = true
			if !known[left[path]] {
				t.Errorf("%T: %s (%s) keeps its line breaks: put it on one line in namesOnLine, or say in notNames that it is no name", msg, path, left[path])
			}
		}
	}
	if old := unused(known, used); len(old) > 0 {
		t.Errorf("in notNames, but on one line or not read: %v", old)
	}
}

// Every other message that brings a name is known to, with the field: what draws it was
// looked at.
func TestEveryNameNotPutOnOneLineIsKnown(t *testing.T) {
	t.Parallel()
	known, used := typeFields(drawnNames), map[string]bool{}
	var isLined, have []string
	for _, msg := range lined {
		isLined = append(isLined, reflect.TypeOf(msg).Name())
	}
	for _, msg := range everyMsg() {
		name := reflect.TypeOf(msg).Name()
		if slices.Contains(isLined, name) {
			continue
		}
		left, names := leftBroken(msg), false
		for _, path := range slices.Sorted(maps.Keys(left)) {
			field := left[path]
			if !nameField.MatchString(field) {
				continue
			}
			names, used[field] = true, true
			if !known[field] {
				t.Errorf("%s: the name %s (%s) is not known: put it on one line in namesOnLine, or where it is drawn (then add it to drawnNames)", name, path, field)
			}
		}
		if names {
			have = append(have, name)
			if !slices.Contains(drawnMsgs, name) {
				t.Errorf("%s brings names: put them on one line in namesOnLine, or where they are drawn (then add it to drawnMsgs)", name)
			}
		}
	}
	for _, name := range drawnMsgs {
		if !slices.Contains(have, name) {
			t.Errorf("%s is in drawnMsgs, but brings no name", name)
		}
	}
	if old := unused(known, used); len(old) > 0 {
		t.Errorf("in drawnNames, but in no message: %v", old)
	}
}

// nameField are the fields that hold a name, by what they are called. Of the messages not in
// lined only these are looked at: a name in a field called otherwise (FieldOption.Option), or
// one of drawnNames drawn as it is in another place, is not found (flat still keeps it on
// one line).
var nameField = regexp.MustCompile(`(?i)\.\w*(name|title|label|header|tags|login|author|person|people)s?$`)

// msgTypes are the names of the message types of the package.
func msgTypes(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, f := range sources(t) {
		ast.Inspect(f, func(n ast.Node) bool {
			if ts, ok := n.(*ast.TypeSpec); ok && strings.HasSuffix(ts.Name.Name, "Msg") {
				if _, iface := ts.Type.(*ast.InterfaceType); !iface {
					out = append(out, ts.Name.Name)
				}
			}
			return true
		})
	}
	slices.Sort(out)
	return out
}

// lined are the messages whose names namesOnLine puts on one line.
var lined = []tea.Msg{scopesLoadedMsg{}, tasksLoadedMsg{}, calendarLoadedMsg{}, groupFieldsMsg{}, detailLoadedMsg{}}

// outerMsgs are the messages that Update or the Closing take before the others' handle (or
// that a command takes): they wrap another, or are not for the screen.
var outerMsgs = []tea.Msg{
	doneMsg{}, editorDoneMsg{}, hereMsg{}, imagesClosedMsg{}, openArrivedMsg{}, quietMsg{}, quitAskedMsg{}, remoteEventMsg{},
}

// everyMsg are the messages of the package.
func everyMsg() []tea.Msg {
	out := slices.Clone(outerMsgs)
	for _, m := range allMsgs {
		out = append(out, m)
	}
	return out
}

// allMsgs are the messages the Model takes, each once (TestMessagesAreListed). One without a
// handle does not compile here.
var allMsgs = []ownMsg{
	actLoadedMsg{}, activitySideMsg{}, addPreviewMsg{}, agentsReadMsg{}, anchorDeleteAskMsg{},
	anchorEditDoneMsg{}, anchorEditReadyMsg{}, anchorLoadedMsg{}, approvalApprovedMsg{},
	approvalDiscardPreviewMsg{}, approvalDiscardedMsg{}, approvalPreparedMsg{}, approvalPreviewTickMsg{},
	approvalsLoadedMsg{}, apvChangedMsg{}, apvEditorDoneMsg{}, apvExcludeMsg{}, apvOptionsMsg{}, askDoneMsg{},
	askPlacedMsg{}, askTickMsg{}, assigneeFilterMsg{}, briefEditDoneMsg{}, briefEditReadyMsg{}, bulkDeleteMsg{},
	bulkFollowersMsg{}, bulkTagsMsg{}, bulkUsersMsg{}, calendarLoadedMsg{}, cardFieldsMsg{}, cardFieldsSavedMsg{},
	chatsGoneMsg{}, commentDoneMsg{}, commentPeopleMsg{}, commentReadyMsg{}, commentSendAskMsg{},
	completedFetchedMsg{}, copyDoneMsg{}, deletePlanMsg{}, depCandidatesMsg{}, deskCopyAskMsg{}, deskDeleteAskMsg{},
	deskGitHubChoicesMsg{}, deskGitHubPreviewMsg{}, deskGitHubSentMsg{}, deskPreviewMsg{}, deskRestoreAskMsg{},
	deskTargetMsg{}, deskTeamsMsg{}, deskTickMsg{}, deskUndoAskMsg{}, detailDebounceMsg{}, detailFetchedMsg{},
	detailLoadSoonMsg{}, detailLoadedMsg{}, editDoneMsg{}, editFieldsMsg{}, editReadyMsg{},
	explainDoneMsg{}, explainSlowMsg{}, fieldPickerMsg{}, fieldSetMsg{}, fieldsOfMsg{}, filterLoadedMsg{}, followersMsg{}, githubFieldsMsg{},
	githubFieldsQueuedMsg{}, githubItemFetchedMsg{}, githubPushAgainMsg{}, githubPushedMsg{}, goalDetailMsg{},
	goalFilledMsg{}, goalListMsg{}, groupBySetMsg{}, groupFieldsMsg{}, imagesReadyMsg{},
	inlineLoadedMsg{}, keysUsedMsg{}, layoutLoadedMsg{}, linkAskMsg{}, linkProjectsMsg{}, localProjectsMsg{},
	membersMsg{}, outboxLoadedMsg{}, overviewAskedMsg{}, overviewLoadedMsg{}, overviewReadMsg{},
	overviewRestedMsg{}, parentCandidatesMsg{}, planLoadedMsg{}, projectDoneMsg{}, projectEditDoneMsg{},
	projectEditReadyMsg{}, projectEditedMsg{}, projectFieldSetMsg{}, projectFieldsMsg{}, projectOpenTickMsg{},
	projectOpenedMsg{}, projectTemplatesMsg{}, proposalEditorMsg{}, proposalsAppliedMsg{}, pullDetailsFetchedMsg{},
	pullReviewsLoadedMsg{}, relationToggledMsg{}, remoteSearchMsg{},
	replyWaivedMsg{}, requestMadeMsg{}, resetAskMsg{}, resetDoneMsg{}, revsMsg{}, savedSearchesLoadedMsg{},
	scopesLoadedMsg{}, sendEditedMsg{}, startTaskReadMsg{}, statusEditDoneMsg{}, statusEditReadyMsg{},
	statusMsg(""), statusesLoadedMsg{}, syncDoneMsg{}, syncTickMsg{}, tagToggledMsg{}, tagsLoadedMsg{}, tagsManageMsg{},
	taskDeletedMsg{}, taskOrderMsg{}, taskTagsMsg{}, taskTemplatesMsg{}, tasksLoadedMsg{}, teamChoiceMsg{},
	timeEntriesMsg{}, timeWrittenMsg{}, unsentCancelMsg{}, unsentDoneMsg{}, unsentEditorMsg{}, unsentOptionsMsg{}, unsentReplacedMsg{},
	unsentSendLaterMsg{}, unsentSentMsg{}, usersLoadedMsg{}, viewGroupSetMsg{}, viewSavedMsg{}, viewsLoadedMsg{},
	waitingLoadedMsg{}, wkDoneMsg{}, wkInterruptedMsg{}, wkLoadedMsg{}, wkReceivedMsg{}, wkStartedMsg{},
	writeDoneMsg{}, writeEditorDoneMsg{}, writeEditorReadyMsg{},
}

// Every message type is in allMsgs or outerMsgs, so that the tests look at it.
func TestMessagesAreListed(t *testing.T) {
	t.Parallel()
	var have []string
	for _, m := range everyMsg() {
		have = append(have, reflect.TypeOf(m).Name())
	}
	slices.Sort(have)
	for _, name := range msgTypes(t) {
		if i, ok := slices.BinarySearch(have, name); ok {
			have = slices.Delete(have, i, i+1)
		} else {
			t.Errorf("%s is not in allMsgs (nor outerMsgs): add it, and put the names it brings on one line (names.go)", name)
		}
	}
	if len(have) > 0 {
		t.Errorf("listed twice, or no message of the package: %v", have)
	}
}
