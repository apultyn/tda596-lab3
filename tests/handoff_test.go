package chord

import (
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestJoinTransfersFilesAndRedirectsStaleRequests(t *testing.T) {
	moved, kept := "first.txt", "second.txt"
	if fileID(moved).Cmp(fileID(kept)) > 0 {
		moved, kept = kept, moved
	}

	originalListener, originalConfig := listenForHandoff(t, fileID(kept))
	original, err := CreateChord(&originalConfig)
	if err != nil {
		t.Fatal(err)
	}
	original.fileDir = t.TempDir()
	serveHandoffNode(t, originalListener, original)
	if err := original.HandleStabilize(); err != nil {
		t.Fatal(err)
	}

	store := func(name, contents string, want *Node) {
		t.Helper()
		request := StoreFileRequest{Name: name, Contents: contents}
		owner, _, err := original.callFileOwner(name, "Chord.StoreFile", request)
		if err != nil {
			t.Fatal(err)
		}
		if owner.Address != want.SelfRef.Address {
			t.Fatalf("stored %q on %s, want %s", name, owner.Address, want.SelfRef.Address)
		}
	}
	store(moved, "move this file", original)
	store(kept, "keep this file", original)

	joiningListener, joiningConfig := listenForHandoff(t, fileID(moved))
	joiningConfig.JoinAddress = originalConfig.BindAddress
	joiningConfig.JoinPort = originalConfig.BindPort
	joining, err := JoinChord(&joiningConfig)
	if err != nil {
		t.Fatal(err)
	}
	joining.fileDir = filepath.Join(t.TempDir(), "files")
	if err := os.WriteFile(joining.fileDir, nil, 0600); err != nil {
		t.Fatal(err)
	}
	serveHandoffNode(t, joiningListener, joining)

	// Force the recipient's disk write to fail and check that the source
	// still serves the file until the next handoff attempt succeeds.
	if err := joining.HandleStabilize(); err == nil {
		t.Fatal("expected the first handoff to fail")
	}
	lookup := func(name, contents string, want *Node) {
		t.Helper()
		owner, file, err := original.callFileOwner(name, "Chord.GetFile", GetFileRequest{Name: name})
		if err != nil {
			t.Fatal(err)
		}
		if owner.Address != want.SelfRef.Address || !file.Found || file.Contents != contents {
			t.Fatalf("lookup %q returned %+v from %s, want %q from %s", name, file, owner.Address, contents, want.SelfRef.Address)
		}
	}
	lookup(moved, "move this file", original)
	if err := os.Remove(joining.fileDir); err != nil {
		t.Fatal(err)
	}
	if err := joining.HandleStabilize(); err != nil {
		t.Fatal(err)
	}

	// The joiner owns the boundary key even before the old successor
	// pointer has caught up.
	lookup(moved, "move this file", joining)
	lookup(kept, "keep this file", original)
	store(moved, "updated after the handoff", joining)
	lookup(moved, "updated after the handoff", joining)
	for _, entry := range []struct {
		node *Node
		name string
	}{{original, kept}, {joining, moved}} {
		files, err := entry.node.storedFiles()
		if err != nil {
			t.Fatal(err)
		}
		if len(files) != 1 || files[0] != entry.name {
			t.Fatalf("files on %s = %v, want [%s]", entry.node.SelfRef.Address, files, entry.name)
		}
	}
}

func listenForHandoff(t *testing.T, id ID) (net.Listener, ChordConfig) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })

	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	config := defaultConfig("127.0.0.1", port)
	config.ID = string(id.Bytes())
	return listener, config
}

func serveHandoffNode(t *testing.T, listener net.Listener, node *Node) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- node.serve(listener) }()
	t.Cleanup(func() {
		listener.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
}
