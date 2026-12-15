package persistence

import "testing"

func TestFileHandlerCloseIsIdempotent(t *testing.T) {
	t.Setenv("PERSIST_FOLDER", t.TempDir())
	h := NewFileHandler()
	if err := h.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := h.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	if err := h.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if err := h.AddEntry("id", nil); err == nil {
		t.Fatal("AddEntry after Close should fail")
	}
}

func TestFileHandlerSetPrefixBeforeInitDoesNotOpenFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PERSIST_FOLDER", dir)
	h := NewFileHandler()
	if err := h.SetPrefix("study"); err != nil {
		t.Fatalf("SetPrefix: %v", err)
	}
	if h.fileHandle != nil {
		t.Fatal("SetPrefix before Init opened a file")
	}
}

func TestTimescaleHandlerCloseWithoutConnection(t *testing.T) {
	h := NewTimescaleHandler()
	if err := h.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := h.AddEntry("id", nil); err == nil {
		t.Fatal("AddEntry without Init should fail")
	}
}
