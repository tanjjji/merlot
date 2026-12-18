package message

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestMessageJSON_RoundTrip(t *testing.T) {
	cases := map[string]Message{
		"user text": {Role: RoleUser, Content: []ContentBlock{TextBlock{Text: "a <b> & c"}}},
		"assistant text with signature": {Role: RoleAssistant, Content: []ContentBlock{
			TextBlock{Text: "thinking", Signature: "sig-1"},
			TextBlock{Text: ""},
		}},
		"tool calls": {Role: RoleAssistant, Content: []ContentBlock{
			ToolCallBlock{ID: "c1", Name: "Bash", Input: json.RawMessage(`{"command":"ls"}`), Signature: "sig-2"},
			ToolCallBlock{ID: "c2", Name: "Bash", Input: json.RawMessage(`{"command":`)},
			ToolCallBlock{ID: "c3", Name: "Bash"},
		}},
		"tool results": {Role: RoleUser, Content: []ContentBlock{
			ToolResultBlock{ToolCallID: "c1", Name: "Bash", Content: "ok"},
			ToolResultBlock{ToolCallID: "c2", Name: "Bash", Content: "", IsError: true},
		}},
		"no content": {Role: RoleUser, Content: []ContentBlock{}},
	}
	for name, want := range cases {
		t.Run(name, func(t *testing.T) {
			data, err := json.Marshal(want)
			if err != nil {
				t.Fatal(err)
			}
			var got Message
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatalf("decoding %s: %v", data, err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got %#v\nwant %#v\njson %s", got, want, data)
			}
		})
	}
}

func TestMessageJSON_Shape(t *testing.T) {
	m := Message{Role: RoleAssistant, Content: []ContentBlock{
		TextBlock{Text: "x"},
		ToolCallBlock{ID: "c1", Name: "Bash", Input: json.RawMessage(`{"command":"ls"}`)},
		ToolCallBlock{ID: "c2", Name: "Bash", Input: json.RawMessage(`not json`)},
		ToolResultBlock{ToolCallID: "c1", Name: "Bash", Content: "out"},
	}}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"role":"assistant","content":[` +
		`{"type":"text","text":"x"},` +
		`{"type":"tool_call","id":"c1","name":"Bash","input":{"command":"ls"}},` +
		`{"type":"tool_call","id":"c2","name":"Bash","input_raw":"not json"},` +
		`{"type":"tool_result","tool_call_id":"c1","name":"Bash","content":"out","is_error":false}]}`
	if string(data) != want {
		t.Errorf("got  %s\nwant %s", data, want)
	}
}

func TestMessageJSON_NullInputDecodesAsEmpty(t *testing.T) {
	var m Message
	if err := json.Unmarshal([]byte(`{"role":"assistant","content":[{"type":"tool_call","id":"c1","name":"Bash","input":null}]}`), &m); err != nil {
		t.Fatal(err)
	}
	if call := m.Content[0].(ToolCallBlock); call.Input != nil {
		t.Errorf("input = %q, want nil", call.Input)
	}
}

func TestMessageJSON_RejectsUnknownData(t *testing.T) {
	cases := map[string]string{
		`{"role":"system","content":[]}`:                       "unknown role",
		`{"role":"user","content":[{"type":"image"}]}`:         `content[0]: unknown block type "image"`,
		`{"role":"user","content":[{"type":"text","text":1}]}`: "content[0]",
	}
	for input, want := range cases {
		var m Message
		err := json.Unmarshal([]byte(input), &m)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want one containing %q", input, err, want)
		}
	}
}
