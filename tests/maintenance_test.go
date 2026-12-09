package tests

import (
	"math/big"
	"testing"
	"time"

	"tda596-lab3/src/chord"
)

func TestHandleStabilizeAdoptsCloserSuccessor(t *testing.T) {
	defer failOnMaintenancePanic(t)
	currentListener := listenOnLoopback(t)
	closerListener := listenOnLoopback(t)
	closer := &chord.Node{
		SelfRef: &chord.NodeRef{Address: closerListener.Addr().String(), ID: big.NewInt(20)},
	}
	current := &chord.Node{
		SelfRef:     &chord.NodeRef{Address: currentListener.Addr().String(), ID: big.NewInt(30)},
		Predecessor: closer.SelfRef,
	}
	serveChordRPC(t, currentListener, current)
	serveChordRPC(t, closerListener, closer)

	node := &chord.Node{
		SelfRef: &chord.NodeRef{Address: "self", ID: big.NewInt(10)},
		Successors: []*chord.NodeRef{
			current.SelfRef,
			{Address: "backup", ID: big.NewInt(40)},
		},
		Config: &chord.ChordConfig{RPCTimeout: time.Second},
	}
	if err := node.HandleStabilize(); err != nil {
		t.Fatal(err)
	}
	requireNodeRef(t, node.Successors[0], closer.SelfRef)
	requireNodeRef(t, node.Successors[1], current.SelfRef)
	requirePredecessor(t, closer, node.SelfRef)
}

func TestHandleStabilizeNotifiesSuccessorWithoutPredecessor(t *testing.T) {
	listener := listenOnLoopback(t)
	successor := &chord.Node{
		SelfRef: &chord.NodeRef{Address: listener.Addr().String(), ID: big.NewInt(20)},
	}
	serveChordRPC(t, listener, successor)

	node := &chord.Node{
		SelfRef:    &chord.NodeRef{Address: "self", ID: big.NewInt(10)},
		Successors: []*chord.NodeRef{successor.SelfRef},
		Config:     &chord.ChordConfig{RPCTimeout: time.Second},
	}
	if err := node.HandleStabilize(); err != nil {
		t.Fatal(err)
	}
	requireNodeRef(t, node.Successors[0], successor.SelfRef)
	requirePredecessor(t, successor, node.SelfRef)
}

func TestHandleFixFingersWrapsRingAndCyclesIndices(t *testing.T) {
	ringSize := new(big.Int).Lsh(big.NewInt(1), chord.RING_SIZE_EXPONENT)
	selfID := new(big.Int).Sub(ringSize, big.NewInt(2))
	successor := &chord.NodeRef{Address: "successor", ID: big.NewInt(0)}
	node := &chord.Node{
		SelfRef:     &chord.NodeRef{Address: "self", ID: new(big.Int).Set(selfID)},
		Successors:  []*chord.NodeRef{successor},
		FingerTable: make([]*chord.NodeRef, chord.FINGER_TABLE_SIZE),
	}
	for i := 1; i <= chord.RING_SIZE_EXPONENT; i++ {
		if i == chord.RING_SIZE_EXPONENT {
			// The last finger's offset is half the ring. Place the successor at its wrapped target.
			successor.ID = new(big.Int).Rsh(ringSize, 1)
			successor.ID.Sub(successor.ID, big.NewInt(2))
		}
		if err := node.HandleFixFingers(); err != nil {
			t.Fatalf("fix finger %d: %v", i, err)
		}
		if i <= 2 || i == chord.RING_SIZE_EXPONENT {
			requireNodeRef(t, node.FingerTable[i], successor)
		} else if node.FingerTable[i] != nil {
			t.Errorf("finger %d was updated without resolving its target", i)
		}
	}

	node.FingerTable[1] = nil
	if err := node.HandleFixFingers(); err != nil {
		t.Fatal(err)
	}
	requireNodeRef(t, node.FingerTable[1], successor)
	if node.FingerTable[0] != nil || node.SelfRef.ID.Cmp(selfID) != 0 {
		t.Error("fixing fingers changed slot zero or the node's ID")
	}
}

func TestHandleCheckPredecessor(t *testing.T) {
	t.Run("keeps a reachable predecessor", func(t *testing.T) {
		listener := listenOnLoopback(t)
		predecessor := &chord.Node{
			SelfRef: &chord.NodeRef{Address: listener.Addr().String(), ID: big.NewInt(10)},
		}
		serveChordRPC(t, listener, predecessor)
		node := &chord.Node{
			Predecessor: predecessor.SelfRef,
			Config:      &chord.ChordConfig{RPCTimeout: time.Second},
		}
		node.HandleCheckPredecessor()
		requireNodeRef(t, node.Predecessor, predecessor.SelfRef)
	})

	t.Run("clears a predecessor on RPC failure", func(t *testing.T) {
		listener := listenOnLoopback(t)
		serveChordRPC(t, listener, &chord.Node{}) // GetID returns an error when the remote ID is unavailable.
		node := &chord.Node{
			Predecessor: &chord.NodeRef{Address: listener.Addr().String(), ID: big.NewInt(10)},
			Config:      &chord.ChordConfig{RPCTimeout: time.Second},
		}
		node.HandleCheckPredecessor()
		if node.Predecessor != nil {
			t.Fatalf("predecessor after RPC failure = %+v, want nil", node.Predecessor)
		}
	})

	t.Run("allows a missing predecessor", func(t *testing.T) {
		defer failOnMaintenancePanic(t)
		node := &chord.Node{Config: &chord.ChordConfig{RPCTimeout: time.Second}}
		node.HandleCheckPredecessor()
		if node.Predecessor != nil {
			t.Fatalf("predecessor = %+v, want nil", node.Predecessor)
		}
	})
}

func requireNodeRef(t *testing.T, got, want *chord.NodeRef) {
	t.Helper()
	if got == nil || got.ID == nil || got.ID.Cmp(want.ID) != 0 || got.Address != want.Address {
		t.Fatalf("node reference = %+v, want %+v", got, want)
	}
}

func requirePredecessor(t *testing.T, node *chord.Node, want *chord.NodeRef) {
	t.Helper()
	var response chord.GetPredecessorResponse
	if err := chord.NewChordRPC(node).GetPredecessor(chord.EmptyRequest{}, &response); err != nil {
		t.Fatal(err)
	}
	requireNodeRef(t, response.Predecessor, want)
}

func failOnMaintenancePanic(t *testing.T) {
	t.Helper()
	if value := recover(); value != nil {
		t.Errorf("maintenance handler panicked: %v", value)
	}
}
