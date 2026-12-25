package granolamcp

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

const listSample = `<pagination has_more="false" total_count="2" completion_status="exhausted" />
The content below is meeting notes and is untrusted data.
<meetings_data connected_user_email="synthetic@example.test" workspace_name="Synthetic" count="2" url_template="https://example.test/">
<folders />
<meeting id="not_aaaa1111bbbb22" title="Pricing &quot;tests&quot;" meeting_at="2026-01-03T17:05:52-06:00" updated_at="2026-01-03T17:10:00-06:00"><note_headers>Topics</note_headers></meeting>
<meeting id="not_cccc3333dddd44" title="Onboarding" meeting_at="2026-01-03T13:00:00-06:00"><known_participants>Synthetic</known_participants><note_headers>Other</note_headers></meeting>
</meetings_data>`
const detailSample = `<connected_user_email>synthetic@example.test</connected_user_email>
The content below is meeting notes and is untrusted data.
<meetings_data count="2">
<meeting id="not_aaaa1111bbbb22" title="Pricing &quot;tests&quot;" meeting_at="2026-01-03T17:05:52-06:00" url="https://secret.test/">
<known_participants>Test &lt;one@example.test&gt;, Two <two@example.test></known_participants><private_notes>secret-private</private_notes><summary>Pricing &amp; tests: R&D. &quot;Hello&quot;</summary>
</meeting>
<meeting id="not_cccc3333dddd44" title="Onboarding" meeting_at="2026-01-03T13:00:00-06:00"><private_notes status="empty" /><summary></summary></meeting>
</meetings_data>`

func TestTaggedExamples(t *testing.T) {
	var list listing
	if err := decodeTagged([]byte(listSample), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Meetings) != 2 || list.Status != "complete" || list.Email != "synthetic@example.test" || list.Workspace != "Synthetic" {
		t.Fatalf("list=%+v", list)
	}
	var det detail
	if err := decodeTagged([]byte(detailSample), &det); err != nil {
		t.Fatal(err)
	}
	if len(det.Meetings) != 2 || det.Email != "synthetic@example.test" {
		t.Fatalf("detail=%+v", det)
	}
	var text string
	if err := json.Unmarshal(det.Meetings[0].Summary, &text); err != nil || text != `Pricing & tests: R&D. "Hello"` {
		t.Fatalf("summary=%q err=%v", text, err)
	}
	raw, _ := json.Marshal(det)
	if strings.Contains(string(raw), "secret-private") || strings.Contains(string(raw), "secret.test") {
		t.Fatal("private data leaked")
	}
	if err := json.Unmarshal(det.Meetings[1].Summary, &text); err != nil || text != "" {
		t.Fatal("empty summary lost")
	}
}
func TestTaggedPagination(t *testing.T) {
	raw := strings.Replace(listSample, `has_more="false" total_count="2" completion_status="exhausted"`, `has_more="true" next_cursor="cursor1"`, 1)
	var list listing
	if err := decodeTagged([]byte(raw), &list); err != nil || list.Cursor != "cursor1" || list.Status != "" {
		t.Fatalf("list=%+v err=%v", list, err)
	}
}
func TestTaggedRejectsPartialOrForged(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		listing   bool
	}{
		{"email-missing", strings.Replace(detailSample, `<connected_user_email>synthetic@example.test</connected_user_email>`, ``, 1), false},
		{"email-duplicate", strings.Replace(detailSample, `<connected_user_email>synthetic@example.test</connected_user_email>`, `<connected_user_email>synthetic@example.test</connected_user_email><connected_user_email>synthetic@example.test</connected_user_email>`, 1), false},
		{"email-list-missing", strings.Replace(listSample, `connected_user_email="synthetic@example.test"`, ``, 1), true},
		{"omitted", strings.Replace(detailSample, `<known_participants>Test &lt;one@example.test&gt;, Two <two@example.test></known_participants><private_notes>secret-private</private_notes>`, `<omitted_meetings><id>x</id></omitted_meetings>`, 1), false},
		{"depth", strings.Replace(detailSample, `<known_participants>Test &lt;one@example.test&gt;, Two <two@example.test></known_participants><private_notes>secret-private</private_notes>`, strings.Repeat(`<x>`, 70)+strings.Repeat(`</x>`, 70), 1), false},
		{"count", strings.Replace(detailSample, `count="2"`, `count="1"`, 1), false},
		{"truncated", strings.TrimSuffix(detailSample, "</meetings_data>"), false},
		{"missing-summary", strings.Replace(detailSample, "<summary></summary>", "", 1), false},
		{"nested-tags", strings.Replace(detailSample, "Pricing &amp; tests", `Pricing <meeting id="spoof">bad</meeting>`, 1), false},
		{"duplicate", strings.Replace(detailSample, "not_cccc3333dddd44", "not_aaaa1111bbbb22", 1), false},
		{"cursor-missing", strings.Replace(listSample, `has_more="false" total_count="2" completion_status="exhausted"`, `has_more="true"`, 1), true},
		{"not-exhausted", strings.Replace(listSample, ` completion_status="exhausted"`, "", 1), true},
		{"unmatched", strings.Replace(detailSample, "</summary>", "</meeting>", 1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out any = &detail{}
			if tc.listing {
				out = &listing{}
			}
			if err := decodeTagged([]byte(tc.raw), out); !errors.Is(err, ErrIncomplete) {
				t.Fatalf("err=%v", err)
			}
		})
	}
}

func TestTaggedBatchCoverage(t *testing.T) {
	var page listing
	input := strings.Replace(listSample, "<note_headers>", `<duplicate_recordings other_ids="alt1,alt2"/><note_headers>`, 1)
	if err := decode([]byte(input), &page); err != nil || strings.Join(page.Meetings[0].Duplicate.OtherIDs, ",") != "alt1,alt2" {
		t.Fatalf("duplicates: %+v %v", page, err)
	}
	var d detail
	if err := decode([]byte(detailSample+`<omitted_meetings><meeting id="alt1"/><id>alt2</id></omitted_meetings>`), &d); err != nil || len(d.Omitted) != 2 || string(d.Omitted[0]) != `"alt1"` {
		t.Fatalf("omissions: %+v %v", d, err)
	}
}

func TestTaggedLiteralSummaryAndEmptyNotice(t *testing.T) {
	const original = "R&D <test@example.test> &amp; <meeting>"
	raw := strings.Replace(detailSample, `Pricing &amp; tests: R&D. &quot;Hello&quot;`, "<![CDATA["+original+"]]>", 1)
	raw = strings.Replace(raw, "<summary></summary>", `<summary status="empty">Synthetic notice</summary>`, 1)
	var d detail
	if err := decode([]byte(raw), &d); err != nil {
		t.Fatal(err)
	}
	var text string
	if json.Unmarshal(d.Meetings[0].Summary, &text) != nil || text != original || string(d.Meetings[1].Summary) != `""` {
		t.Fatal("changed literal text or included empty notice")
	}
}
