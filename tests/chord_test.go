package tests

import (
	"math/big"
	"net"
	"net/rpc"
	"strconv"
	"testing"
	"time"

	"tda596-lab3/src/chord"
)

func TestJoinChordFollowsRPCReferral(t *testing.T) {
	firstListener := listenOnLoopback(t)
	secondListener := listenOnLoopback(t)
	first := &chord.Node{SelfRef: &chord.NodeRef{Address: firstListener.Addr().String(), ID: big.NewInt(10)}}
	second := &chord.Node{SelfRef: &chord.NodeRef{Address: secondListener.Addr().String(), ID: big.NewInt(20)}}
	first.Successors = []*chord.NodeRef{second.SelfRef}
	second.Successors = []*chord.NodeRef{first.SelfRef}
	serveChordRPC(t, firstListener, first)
	serveChordRPC(t, secondListener, second)

	config := chord.ChordConfig{
		BindAddress:    "127.0.0.1",
		BindPort:       "0",
		JoinAddress:    "127.0.0.1",
		JoinPort:       strconv.Itoa(firstListener.Addr().(*net.TCPAddr).Port),
		SuccessorCount: 1,
		ID:             "\x19",
		RPCTimeout:     time.Second,
	}
	joined, err := chord.JoinChord(&config)
	if err != nil {
		t.Fatal(err)
	}
	successor := joined.Successors[0]
	if successor == nil || successor.ID == nil ||
		successor.Address != first.SelfRef.Address || successor.ID.Cmp(first.SelfRef.ID) != 0 {
		t.Fatalf("got successor %+v, want %+v after wrapping around the ring", successor, first.SelfRef)
	}

	client, err := rpc.Dial("tcp", first.SelfRef.Address)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	var reply chord.FindSuccessorResponse
	if err := client.Call("Chord.FindSuccessor", chord.FindSuccessorRequest{}, &reply); err == nil {
		t.Fatal("expected an RPC error for an omitted request ID")
	}
}

func TestFindSuccessorSkipsIncompleteFingersAndCopiesID(t *testing.T) {
	finger := &chord.NodeRef{Address: "finger", ID: big.NewInt(25)}
	node := &chord.Node{
		SelfRef:    &chord.NodeRef{Address: "self", ID: big.NewInt(10)},
		Successors: []*chord.NodeRef{{Address: "successor", ID: big.NewInt(20)}},
		FingerTable: []*chord.NodeRef{
			nil, finger,
			{Address: "past target", ID: big.NewInt(40)},
			{Address: "at target", ID: big.NewInt(30)},
			{Address: "missing ID"},
			nil,
		},
	}

	found, next := node.FindSuccessor(big.NewInt(30))
	if found || next == nil || next.ID == nil || next.Address != finger.Address || next.ID.Cmp(finger.ID) != 0 {
		t.Fatalf("got (%v, %+v), want a referral to %+v", found, next, finger)
	}
	next.Address = "changed"
	next.ID.SetInt64(99)
	if finger.Address != "finger" || finger.ID.Int64() != 25 {
		t.Fatalf("changing the reply changed the routing table: %+v", finger)
	}

	rpcService := chord.NewChordRPC(node)
	var reply chord.FindSuccessorResponse
	node.Successors[0] = nil
	if err := rpcService.FindSuccessor(chord.FindSuccessorRequest{ID: big.NewInt(30)}, &reply); err == nil {
		t.Fatal("expected an error for an empty successor slot")
	}
}

func listenOnLoopback(t *testing.T) net.Listener {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	return listener
}

func serveChordRPC(t *testing.T, listener net.Listener, node *chord.Node) {
	t.Helper()
	server := rpc.NewServer()
	if err := server.RegisterName("Chord", chord.NewChordRPC(node)); err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go server.ServeConn(conn)
		}
	}()
}
