package sensecore

import (
	"testing"

	"github.com/yiffyi/spire-sensecore-plugin/internal/protocol"
)

func TestChallengeRequiresOneCompleteLogLine(t *testing.T) {
	record, err := protocol.Record(protocol.NewChallenge())
	if err != nil {
		t.Fatal(err)
	}
	line := record + "\n"
	page := logPage{Entries: []logEntry{
		{Type: "LOG", Content: []byte(record)},
		{Type: "LOG", Content: []byte("\n")},
		{Type: "LOG", Content: []byte("prefix " + line)},
		{Type: "LOG", Content: []byte(record + " \n")},
		{Type: "LOG", Content: []byte(line + "suffix\n")},
		{Type: "LOG", Content: []byte(record + "\r\n")},
		{Type: "NOTICE", Content: []byte(line)},
	}}
	if page.hasRecord(record) {
		t.Fatal("accepted a fragment, embedded record or non-log entry")
	}
	page.Entries = append(page.Entries, logEntry{Type: "LOG", Content: []byte(line)})
	if !page.hasRecord(record) {
		t.Fatal("missed complete challenge line")
	}
}
