package upstream

import (
	"strings"
	"testing"
)

func TestMeteredStreamUsesLastSnapshot(t *testing.T) {
	stream := `data: {"usage":{"prompt_tokens":3,"completion_tokens":1}}
data: {"response":{"usage":{"input_tokens":3,"output_tokens":7,"total_tokens":10}}}
data: [DONE]
`
	var got []Usage
	_, _, err := readMeteredConversation(strings.NewReader(stream), nil, false, func(u Usage) { got = append(got, u) })
	if err != nil || len(got) != 1 || got[0] != (Usage{3, 7, 10}) {
		t.Fatal(got, err)
	}
}
