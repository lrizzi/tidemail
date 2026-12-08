package ui

import (
	"slices"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/allisonhere/tidemail/internal/config"
	"github.com/allisonhere/tidemail/internal/db"
)

// openOldestFirst loads count messages into a newly opened mailbox with the
// oldest-first order on. IDs run newest (1) to oldest (count).
func openOldestFirst(t *testing.T, count int, threaded bool) (Model, []db.Message) {
	t.Helper()
	m, msgs := newMailboxListModel(7, count)
	m.clearMessages()
	m.cfg.Display.OldestFirst = true
	m.cfg.Display.ThreadedConversations = threaded
	return loadList(m, msgs), msgs
}

func loadList(m Model, msgs []db.Message) Model {
	next, _ := m.Update(MessagesLoadedMsg{MailboxID: 7, Messages: slices.Clone(msgs)})
	return next.(Model)
}

func assertAtBottom(t *testing.T, m Model, wantID int64) {
	t.Helper()
	count := m.activeMessageRowCount()
	if m.messageCursor != count-1 || m.currentRowMessage().ID != wantID {
		t.Fatalf("cursor %d of %d on message %d, want the bottom row on %d", m.messageCursor, count, m.currentRowMessage().ID, wantID)
	}
	if want := max(0, count-m.articleRowsVisible()); m.listOffset != want {
		t.Fatalf("offset %d, want %d so the last screenful shows", m.listOffset, want)
	}
}

func TestOldestFirstOpensOnBottomRow(t *testing.T) {
	for _, threaded := range []bool{false, true} {
		m, _ := openOldestFirst(t, 30, threaded)
		if got := m.rowMessage(0).ID; got != 30 {
			t.Fatalf("threaded=%v: top row is %d, want the oldest message", threaded, got)
		}
		assertAtBottom(t, m, 1)
	}
}

func TestOldestFirstSwitchingFolderStartsAtBottom(t *testing.T) {
	m, msgs := openOldestFirst(t, 30, false)
	m.messageCursor, m.listOffset = 3, 0
	m.expansionView = conversationView{kind: rowKindMailbox, mailboxID: 99}
	m = loadList(m, msgs)
	assertAtBottom(t, m, 1)
}

func TestOldestFirstArrivalKeepsSelectionAndShowsNewMail(t *testing.T) {
	m, msgs := openOldestFirst(t, 30, false)
	m = loadList(m, append([]db.Message{arrival(7)}, msgs...))
	if got := m.currentRowMessage().ID; got != 1 {
		t.Fatalf("selection moved to %d", got)
	}
	if last := m.activeMessageRowCount() - 1; m.rowMessage(last).ID != 999 || last >= m.listOffset+m.articleRowsVisible() {
		t.Fatalf("new mail is not visible at the bottom (offset %d)", m.listOffset)
	}
}

func TestOldestFirstRemovingBottomRowsKeepsListFull(t *testing.T) {
	m, _ := openOldestFirst(t, 30, false)
	for id := int64(1); id <= 5; id++ {
		m.removeMessageFromMemory(id)
		assertAtBottom(t, m, id+1)
	}
}

func TestOldestFirstKeepsUnreadAndStarredGroupsOnTop(t *testing.T) {
	m, msgs := newMailboxListModel(7, 4)
	m.clearMessages()
	m.cfg.Display.OldestFirst = true
	m.cfg.Display.UnreadFirst = true
	m.starredFirst = true
	msgs[0].Read, msgs[2].Read, msgs[3].Read = true, true, true
	msgs[2].Starred = true
	for _, threaded := range []bool{false, true} {
		m.cfg.Display.ThreadedConversations = threaded
		m = loadList(m, msgs)
		var got []int64
		for i := range m.activeMessageRowCount() {
			got = append(got, m.rowMessage(i).ID)
		}
		if want := []int64{3, 2, 4, 1}; !slices.Equal(got, want) {
			t.Fatalf("threaded=%v: order %v, want %v", threaded, got, want)
		}
	}
}

func TestOldestFirstPlacesConversationByNewestMessage(t *testing.T) {
	m, _ := newMailboxListModel(7, 0)
	m.cfg.Display.OldestFirst = true
	m.cfg.Display.ThreadedConversations = true
	m = loadList(m, []db.Message{
		{ID: 3, MailboxID: 7, MessageID: "<b@x>", InReplyTo: "<a@x>", Subject: "Re: plan", Date: time.Unix(300, 0)},
		{ID: 2, MailboxID: 7, MessageID: "<c@x>", Subject: "other", Date: time.Unix(200, 0)},
		{ID: 1, MailboxID: 7, MessageID: "<a@x>", Subject: "plan", Date: time.Unix(100, 0)},
	})
	if m.activeMessageRowCount() != 2 || m.rowMessage(0).ID != 2 {
		t.Fatalf("unexpected rows: %+v", m.messageRows)
	}
	assertAtBottom(t, m, 1) // its parent, the oldest message
}

// Older mail is above the first row in this order, so Up there fetches it and
// Down on the starting row must not.
func TestOldestFirstPagesInOlderMailFromTheTop(t *testing.T) {
	m, _ := openOldestFirst(t, 30, false)
	database, err := db.OpenPath(t.TempDir() + "/mail.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	m.db = database

	for _, key := range []tea.KeyType{tea.KeyDown, tea.KeyPgDown} {
		if _, cmd := m.handleMainKey(tea.KeyMsg{Type: key}); cmd != nil {
			t.Fatalf("%v on the bottom row ran a command", key)
		}
	}
	m.messageCursor, m.listOffset = 0, 0
	for _, key := range []tea.KeyType{tea.KeyUp, tea.KeyPgUp} {
		_, cmd := m.handleMainKey(tea.KeyMsg{Type: key})
		if cmd == nil {
			t.Fatalf("%v on the first row did not page in older mail", key)
		}
		if _, ok := cmd().(OlderMessagesLoadedMsg); !ok {
			t.Fatalf("%v on the first row ran another command", key)
		}
	}
}

func TestOldestFirstDraftsStartAtBottomInEitherLoadOrder(t *testing.T) {
	for _, draftsFirst := range []bool{false, true} {
		m, _ := newMailboxListModel(7, 0)
		m.mailboxes[0].Name = "Drafts"
		m.mailboxes[0].Flags = []string{`\Drafts`}
		m.rebuildSidebar()
		for i, row := range m.sidebarRows {
			if row.kind == rowKindMailbox && row.mailboxID == 7 {
				m.sidebarCursor = i
			}
		}
		if !m.selectedDraftsMailbox() {
			t.Fatal("setup: Drafts is not selected")
		}
		m.cfg.Display.OldestFirst = true
		loads := []tea.Msg{
			MessagesLoadedMsg{MailboxID: 7},
			DraftsLoadedMsg{MailboxID: 7, Drafts: []db.Draft{{ID: 3}, {ID: 2}, {ID: 1}}},
		}
		if draftsFirst {
			slices.Reverse(loads)
		}
		for _, msg := range loads {
			next, _ := m.Update(msg)
			m = next.(Model)
		}
		if m.messageCursor != 2 || m.drafts[2].ID != 3 {
			t.Fatalf("draftsFirst=%v: cursor %d, drafts %+v", draftsFirst, m.messageCursor, m.drafts)
		}
	}
}

func TestOldestFirstSettingToggles(t *testing.T) {
	cfg := config.DefaultConfig()
	if cfg.Display.OldestFirst {
		t.Fatal("oldest first must be off by default")
	}
	s := newSettings(cfg, settingsUpdateState{})
	if !slices.Contains(s.sectionFields(ssDisplay), sfOldestFirst) {
		t.Fatal("Oldest first is missing from Display")
	}
	s.setFocusedPane(settingsPaneDetail)
	s.setFocusedField(sfOldestFirst)
	s, _, _ = s.Update(tea.KeyMsg{Type: tea.KeySpace}, DefaultKeys)
	if !s.ApplyTo(cfg).Display.OldestFirst {
		t.Fatal("Space did not turn on Oldest first")
	}
}

// The list order never reorders a conversation's own messages.
func TestOldestFirstLeavesConversationOrderAlone(t *testing.T) {
	for _, newestParent := range []bool{false, true} {
		m := expandableModel(t)
		m.cfg.Display.OldestFirst = true
		m.cfg.Display.ConversationNewestParent = newestParent
		m.messageRows = nil // no selection for the new order to reveal
		m.applyFilter()
		m.messageCursor = m.indexOfMessageSelection(6, true)
		m.toggleCurrentConversation()
		want := []int64{4, 5, 6}
		if newestParent {
			slices.Reverse(want)
		}
		for i, id := range want {
			if got := m.rowMessage(m.messageCursor + i).ID; got != id {
				t.Fatalf("newestParent=%v: row %d is %d, want %d", newestParent, i, got, id)
			}
		}
	}
}

func TestOldestFirstExpandingBottomConversationShowsItsMessages(t *testing.T) {
	m, msgs := newMailboxListModel(7, 30)
	m.clearMessages()
	m.cfg.Display.OldestFirst = true
	m.cfg.Display.ThreadedConversations = true
	for i := range 3 {
		msgs[i].MessageID = "<root>"
	}
	m = loadList(m, msgs)
	assertAtBottom(t, m, 3)
	m = conversationKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	last := m.activeMessageRowCount() - 1
	if m.rowMessage(last).ID != 1 || m.currentRowMessage().ID != 3 || m.contentMessageID != 3 {
		t.Fatalf("rows or preview wrong: last %d, current %d", m.rowMessage(last).ID, m.currentRowMessage().ID)
	}
	if last >= m.listOffset+m.articleRowsVisible() || m.messageCursor < m.listOffset {
		t.Fatalf("expanded messages are off screen (offset %d, last %d)", m.listOffset, last)
	}
	m = conversationKey(m, tea.KeyMsg{Type: tea.KeyEnter})
	assertAtBottom(t, m, 3)
}
