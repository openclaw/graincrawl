package granolamcp

import (
	"encoding/json"
	"encoding/xml"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

type taggedMeeting struct {
	OtherIDs         []string
	ID, Title, Start string
	Summary          strings.Builder
	HasSummary       bool
	SummaryStatus    string
}

func taggedAttrs(v []xml.Attr) (map[string]string, error) {
	out := make(map[string]string, len(v))
	for _, a := range v {
		if a.Name.Space != "" {
			return nil, ErrIncomplete
		}
		if _, ok := out[a.Name.Local]; ok {
			return nil, ErrIncomplete
		}
		out[a.Name.Local] = a.Value
	}
	return out, nil
}

func taggedEscapedAmpersands(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '&' {
			b.WriteByte(s[i])
			continue
		}
		semi := strings.IndexByte(s[i:min(len(s), i+32)], ';')
		if semi > 1 && semi < 32 {
			entity := s[i+1 : i+semi]
			valid := true
			for _, r := range entity {
				if !(r == '#' || r == 'x' || r == 'X' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z') {
					valid = false
					break
				}
			}
			if valid {
				b.WriteByte('&')
				continue
			}
		}
		b.WriteString("&amp;")
	}
	return b.String()
}

var attendeeAddress = regexp.MustCompile(`<([^<>@[:space:]]+@[^<>@[:space:]]+)>`)

func normalizeTagged(s string) string {
	var b strings.Builder
	for {
		before, rest, found := strings.Cut(s, "<![CDATA[")
		b.WriteString(taggedEscapedAmpersands(attendeeAddress.ReplaceAllString(before, "&lt;$1&gt;")))
		if !found {
			return b.String()
		}
		literal, tail, closed := strings.Cut(rest, "]]>")
		if !closed {
			return ""
		}
		b.WriteString("<![CDATA[")
		b.WriteString(literal)
		b.WriteString("]]>")
		s = tail
	}
}

func decodeTagged(raw []byte, out any) error {
	if len(raw) > 8<<20 || !utf8.Valid(raw) {
		return ErrIncomplete
	}
	_, isListing := out.(*listing)
	_, isDetail := out.(*detail)
	if !isListing && !isDetail {
		return ErrIncomplete
	}
	decoder := xml.NewDecoder(strings.NewReader("<root>" + normalizeTagged(string(raw)) + "</root>"))
	decoder.Entity = xml.HTMLEntity
	var stack []string
	var email strings.Builder
	var page map[string]string
	var metadata map[string]string
	var current *taggedMeeting
	var meetings []taggedMeeting
	var omitted []string
	var field string
	emailSeen := false
	var summaryDepth int
	for {
		tok, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return ErrIncomplete
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Space != "" {
				return ErrIncomplete
			}
			parent := strings.Join(stack, "/")
			name := t.Name.Local
			if summaryDepth > 0 {
				return ErrIncomplete
			}
			attrs, err := taggedAttrs(t.Attr)
			if err != nil {
				return err
			}
			switch name {
			case "root":
				if parent != "" {
					return ErrIncomplete
				}
			case "pagination":
				if parent != "root" || page != nil {
					return ErrIncomplete
				}
				page = attrs
			case "connected_user_email":
				if parent != "root" || field != "" || emailSeen {
					return ErrIncomplete
				}
				emailSeen = true
				field = name
			case "meetings_data":
				if parent != "root" || metadata != nil {
					return ErrIncomplete
				}
				metadata = attrs
			case "omitted_meetings":
				if !isDetail || (parent != "root" && parent != "root/meetings_data") || omitted != nil {
					return ErrIncomplete
				}
				omitted, err = taggedIDs(decoder, t, attrs, "ids")
				if err != nil {
					return err
				}
				continue
			case "duplicate_recordings":
				if parent != "root/meetings_data/meeting" || current == nil || current.OtherIDs != nil {
					return ErrIncomplete
				}
				current.OtherIDs, err = taggedIDs(decoder, t, attrs, "other_ids")
				if err != nil {
					return err
				}
				continue
			case "meeting":
				if parent != "root/meetings_data" || current != nil {
					return ErrIncomplete
				}
				if !validID(attrs["id"]) {
					return ErrIncomplete
				}
				current = &taggedMeeting{ID: attrs["id"], Title: attrs["title"], Start: attrs["meeting_at"]}
			case "summary":
				if parent != "root/meetings_data/meeting" || current == nil || current.HasSummary {
					return ErrIncomplete
				}
				if attrs["status"] != "" && attrs["status"] != "empty" && attrs["status"] != "available" {
					return ErrIncomplete
				}
				current.SummaryStatus = attrs["status"]
				current.HasSummary = true
				summaryDepth = len(stack) + 1
			}
			if len(stack) >= 64 {
				return ErrIncomplete
			}
			stack = append(stack, name)
		case xml.CharData:
			if summaryDepth > 0 && current != nil {
				current.Summary.Write([]byte(t))
			} else if field == "connected_user_email" && len(stack) == 2 {
				email.Write([]byte(t))
			}
		case xml.EndElement:
			if len(stack) == 0 || stack[len(stack)-1] != t.Name.Local {
				return ErrIncomplete
			}
			switch t.Name.Local {
			case "summary":
				if summaryDepth != len(stack) {
					return ErrIncomplete
				}
				summaryDepth = 0
			case "meeting":
				if current == nil {
					return ErrIncomplete
				}
				meetings = append(meetings, *current)
				current = nil
			case "connected_user_email":
				field = ""
			}
			stack = stack[:len(stack)-1]
		}
	}
	if len(stack) != 0 || metadata == nil || current != nil {
		return ErrIncomplete
	}
	count, err := strconv.Atoi(metadata["count"])
	if err != nil || count != len(meetings) || count < 0 {
		return ErrIncomplete
	}
	list := make([]map[string]any, 0, len(meetings))
	seen := map[string]bool{}
	for _, m := range meetings {
		if seen[m.ID] {
			return ErrIncomplete
		}
		seen[m.ID] = true
		if isDetail && !m.HasSummary {
			return ErrIncomplete
		}
		item := map[string]any{"id": m.ID, "title": m.Title, "meeting_at": m.Start}
		if isDetail {
			item["summary"] = m.Summary.String()
			if m.SummaryStatus == "empty" {
				item["summary"] = ""
			}
		}
		if len(m.OtherIDs) > 0 {
			item["duplicate_recordings"] = map[string]any{"other_ids": m.OtherIDs}
		}
		list = append(list, item)
	}
	for _, id := range omitted {
		if seen[id] {
			return ErrIncomplete
		}
	}
	result := map[string]any{"meetings": list}
	if isListing {
		if page == nil {
			return ErrIncomplete
		}
		more, ok := page["has_more"]
		if !ok || (more != "true" && more != "false") {
			return ErrIncomplete
		}
		status := page["completion_status"]

		cursor := page["next_cursor"]
		if status == "incomplete" {
			result["completion_status"] = "incomplete"
		} else if more == "true" && strings.TrimSpace(cursor) == "" || more == "false" && cursor != "" {
			return ErrIncomplete
		}
		if status != "incomplete" && more == "false" {
			if status != "exhausted" {
				return ErrIncomplete
			}
			result["completion_status"] = "complete"
		} else {
			result["next_cursor"] = cursor
		}
		if strings.TrimSpace(metadata["connected_user_email"]) == "" {
			return ErrIncomplete
		}
		result["connected_user_email"] = metadata["connected_user_email"]
		result["workspace_name"] = metadata["workspace_name"]
	} else {
		if page != nil {
			return ErrIncomplete
		}
		if !emailSeen || strings.TrimSpace(email.String()) == "" {
			return ErrIncomplete
		}
		result["connected_user_email"] = strings.TrimSpace(email.String())
		result["omitted_meetings"] = omitted
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return ErrIncomplete
	}
	if err := json.Unmarshal(encoded, out); err != nil {
		return ErrIncomplete
	}
	return nil
}

func taggedIDs(decoder *xml.Decoder, start xml.StartElement, attrs map[string]string, key string) ([]string, error) {
	var refs struct {
		Text     string `xml:",chardata"`
		Children []struct {
			XMLName xml.Name
			ID      string     `xml:"id,attr"`
			Text    string     `xml:",chardata"`
			Nested  []struct{} `xml:",any"`
		} `xml:",any"`
	}
	if decoder.DecodeElement(&refs, &start) != nil {
		return nil, ErrIncomplete
	}
	raw := strings.TrimSpace(refs.Text)
	if a := attrs[key]; a != "" {
		if raw != "" {
			return nil, ErrIncomplete
		}
		raw = a
	}
	var ids []string
	if raw != "" {
		if strings.HasPrefix(raw, "[") {
			if json.Unmarshal([]byte(raw), &ids) != nil {
				return nil, ErrIncomplete
			}
		} else {
			ids = strings.Split(raw, ",")
		}
	}
	for _, child := range refs.Children {
		if raw != "" || child.XMLName.Space != "" || len(child.Nested) > 0 {
			return nil, ErrIncomplete
		}
		text := strings.TrimSpace(child.Text)
		switch child.XMLName.Local {
		case "id", "meeting_id":
			if child.ID != "" {
				return nil, ErrIncomplete
			}
			ids = append(ids, text)
		case "meeting":
			if text != "" {
				return nil, ErrIncomplete
			}
			ids = append(ids, child.ID)
		case "other_ids":
			if key != "other_ids" || child.ID != "" {
				return nil, ErrIncomplete
			}
			ids = append(ids, strings.Split(text, ",")...)
		default:
			return nil, ErrIncomplete
		}
	}
	if len(ids) == 0 {
		return nil, ErrIncomplete
	}
	seen := map[string]bool{}
	for i, id := range ids {
		id = strings.TrimSpace(id)
		if !validID(id) || strings.ContainsAny(id, " <>\\\"") || seen[id] {
			return nil, ErrIncomplete
		}
		seen[id] = true
		ids[i] = id
	}
	return ids, nil
}
