package persistence

import (
	"strings"
	"testing"
)

func FuzzParseMode(f *testing.F) {
	f.Add("")
	f.Add("file")
	f.Add("timescale")
	f.Add("off")
	f.Add("TIMESCALE-extra")

	f.Fuzz(func(t *testing.T, input string) {
		mode := ParseMode(input)
		switch mode {
		case Off, File, Db:
		default:
			t.Fatalf("ParseMode(%q) returned unknown mode %q", input, mode)
		}
		if again := ParseMode(string(mode)); again != mode {
			t.Fatalf("ParseMode is not idempotent for %q: %q -> %q", input, mode, again)
		}
	})
}

func FuzzJsonEventScan(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte(`{"id":"a","msg":"b"}`))
	f.Add([]byte(`null`))
	f.Add([]byte(`[1,2,3]`))

	f.Fuzz(func(t *testing.T, data []byte) {
		var event JsonEvent
		if err := event.Scan(data); err != nil {
			return
		}
		if _, err := event.Value(); err != nil {
			t.Fatalf("scanned event cannot be encoded: %v", err)
		}
	})
}

func FuzzTsConnectionFormatting(f *testing.F) {
	f.Add("localhost", 5432, "db", "user", "pass")
	f.Add("", -1, "", "", "")
	f.Add("host", 0, "n\"ame", "u'ser", "pass\nword")

	f.Fuzz(func(t *testing.T, host string, port int, db, user, password string) {
		conn := &TsConnection{Host: host, Port: port, DBName: db, User: user, Password: password}
		if got := conn.AsRConnection(); !strings.HasPrefix(got, "dbConnect(") {
			t.Fatalf("AsRConnection = %q", got)
		}
		if got := conn.AsDbUri(); !strings.HasPrefix(got, "postgres://") {
			t.Fatalf("AsDbUri = %q", got)
		}
	})
}

func FuzzFileHandlerCreateFilename(f *testing.F) {
	f.Add("study", 0, 0)
	f.Add("prefix with space", 3, 2)
	f.Add("", -1, -1)

	f.Fuzz(func(t *testing.T, prefix string, participant, pass int) {
		t.Setenv("PERSIST_FOLDER", t.TempDir())
		h := NewFileHandler()
		h.prefix = prefix
		h.participantNum = participant
		h.passNum = pass
		name := h.createFilename()
		if !strings.HasSuffix(name, ".txt") {
			t.Fatalf("createFilename = %q", name)
		}
	})
}
