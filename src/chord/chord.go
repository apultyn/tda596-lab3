package chord

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/rpc"
	"strings"
	"sync"
)

const FINGER_TABLE_SIZE = 161 // since sha1 returns 160 bit value, and we want to index from 1
const RING_SIZE_EXPONENT = 160
const SEARCH_MAX_STEPS = 1000

type ID = *big.Int

// NodeRef identifies a Chord node and tells peers how to contact it.
type NodeRef struct {
	// Concatenation of ip and port: "<IP>:<Port>"
	Address string
	// ID is read-only while this reference is stored in a routing table.
	ID ID
}

func (ref *NodeRef) isComplete() bool {
	return ref != nil && ref.Address != "" && ref.ID != nil
}

func (ref *NodeRef) clone() *NodeRef {
	if ref == nil {
		return nil
	}
	snapshot := *ref
	if ref.ID != nil {
		snapshot.ID = new(big.Int).Set(ref.ID)
	}
	return &snapshot
}

// The state of a Chord node

type Node struct {
	SelfRef     *NodeRef
	Successors  []*NodeRef
	Predecessor *NodeRef
	FingerTable []*NodeRef
	next        int
	Config      *ChordConfig
	mu          sync.Mutex

	Files map[string]string
}

type Command string

const (
	LookupCmd     Command = "Lookup"
	StoreFileCmd  Command = "StoreFile"
	PrintStateCmd Command = "PrintState"
	ExitCmd       Command = "Exit"
)

func (node *Node) Listen(address string, port string) error {
	server := rpc.NewServer()
	if err := server.RegisterName("Chord", NewChordRPC(node)); err != nil {
		return fmt.Errorf("register Chord RPC: %w", err)
	}

	listener, err := net.Listen("tcp", net.JoinHostPort(address, port))
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	defer listener.Close()

	for {
		conn, err := listener.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}

		go server.ServeConn(conn)
	}
}

func handleCommands(input io.Reader) error {
	scanner := bufio.NewScanner(input)
	for scanner.Scan() {
		cmd, arg, err := parseCommand(scanner.Text())
		if err != nil {
			return fmt.Errorf("parse command: %w", err)
		}
		if cmd == "" {
			continue
		}
		switch cmd {
		case ExitCmd:
			return nil
		case LookupCmd:
			err = handleLookupCmd(arg)
		case StoreFileCmd:
			err = handleStoreFileCmd(arg)
		case PrintStateCmd:
			err = handlePrintStateCmd()
		}

		if err != nil {
			return fmt.Errorf("command error: %w", err)
		}

	}
	return scanner.Err()
}

func parseCommand(line string) (Command, string, error) {
	line = strings.TrimSpace(line)
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return "", "", nil
	}

	cmd := Command(fields[0])
	arg := strings.TrimSpace(line[len(fields[0]):])

	switch cmd {
	case LookupCmd, StoreFileCmd:
		if arg == "" {
			return "", "", fmt.Errorf("%s requires a filename or path", cmd)
		}
	case PrintStateCmd, ExitCmd:
		if arg != "" {
			return "", "", fmt.Errorf("%s takes no arguments", cmd)
		}
	default:
		return "", "", fmt.Errorf("unknown command %q", cmd)
	}

	return cmd, arg, nil
}

func CreateChord(config *ChordConfig) (*Node, error) {
	node := initNode(config)
	for i := range config.SuccessorCount {
		node.Successors[i] = node.SelfRef
	}

	for i := range FINGER_TABLE_SIZE - 1 {
		node.FingerTable[i+1] = node.SelfRef
	}

	return node, nil
}

func JoinChord(config *ChordConfig) (*Node, error) {
	if config.SuccessorCount < 1 {
		return nil, errors.New("joining requires at least one successor slot")
	}
	node := initNode(config)
	address := net.JoinHostPort(config.JoinAddress, config.JoinPort)
	successor, err := node.find(node.SelfRef.ID, address)
	if err != nil {
		return nil, fmt.Errorf("join Chord: %w", err)
	}
	node.Successors[0] = successor
	return node, nil
}

func initNode(config *ChordConfig) *Node {
	return &Node{
		SelfRef:     &NodeRef{Address: net.JoinHostPort(config.BindAddress, config.BindPort), ID: new(big.Int).SetBytes([]byte(config.ID))},
		Successors:  make([]*NodeRef, config.SuccessorCount),
		FingerTable: make([]*NodeRef, FINGER_TABLE_SIZE),
		Config:      config,
	}
}

func handleLookupCmd(path string) error { return nil }

func handleStoreFileCmd(path string) error { return nil }

func handlePrintStateCmd() error {
	return nil
}

func (node *Node) FindSuccessor(id ID) (bool, *NodeRef) {
	node.mu.Lock()
	defer node.mu.Unlock()

	if id == nil || !node.SelfRef.isComplete() || len(node.Successors) == 0 {
		return false, nil
	}
	successor := node.Successors[0]
	if !successor.isComplete() {
		return false, nil
	}

	if checkIfInRange(id, node.SelfRef.ID, successor.ID) {
		return true, successor.clone()
	}
	return false, node.closestPrecedingNode(id).clone()
}

func (node *Node) closestPrecedingNode(id ID) *NodeRef {
	selfID := node.SelfRef.ID
	for i := len(node.FingerTable) - 1; i > 0; i-- {
		finger := node.FingerTable[i]
		if finger.isComplete() && finger.ID.Cmp(selfID) != 0 && finger.ID.Cmp(id) != 0 &&
			checkIfInRange(finger.ID, selfID, id) {
			return finger
		}
	}
	return node.Successors[0]
}

func (node *Node) find(id ID, address string) (*NodeRef, error) {
	if id == nil {
		return nil, errors.New("find successor requires an ID")
	}
	request := FindSuccessorRequest{ID: id}
	for range SEARCH_MAX_STEPS {
		var res FindSuccessorResponse
		if err := node.call(address, "Chord.FindSuccessor", request, &res); err != nil {
			return nil, fmt.Errorf("find successor via %s: %w", address, err)
		}
		if !res.NextNode.isComplete() {
			return nil, fmt.Errorf("find successor via %s: incomplete node reference", address)
		}
		if res.Found {
			return res.NextNode, nil
		}
		address = res.NextNode.Address
	}
	return nil, fmt.Errorf("successor lookup exceeded %d steps", SEARCH_MAX_STEPS)
}

// checkIfInRange reports whether id is in (startID, endID] on the ring.
func checkIfInRange(id, startID, endID ID) bool {
	afterStart := id.Cmp(startID) > 0
	atOrBeforeEnd := id.Cmp(endID) <= 0
	if startID.Cmp(endID) < 0 {
		return afterStart && atOrBeforeEnd
	}
	// Equal endpoints cover one full turn around the ring.
	return afterStart || atOrBeforeEnd
}

func (node *Node) HandleStabilize() error {
	successor := node.Successors[0]

	var getPredRes GetPredecessorResponse
	if err := node.call(successor.Address, "Chord.GetPredecessor", &EmptyRequest{}, &getPredRes); err != nil {
		return fmt.Errorf("find predecessor via %s: %w", successor.Address, err)
	}
	successorPredecessor := getPredRes.Predecessor

	if successorPredecessor != nil && checkIfInRange(successorPredecessor.ID, node.SelfRef.ID, successor.ID) {
		for i := len(node.Successors) - 1; i > 0; i-- {
			node.Successors[i] = node.Successors[i-1]
		}
		node.Successors[0] = successorPredecessor
		successor = successorPredecessor
	}

	req := NotifyRequest{Candidate: *node.SelfRef}
	var notRes NotifyResponse
	if err := node.call(successor.Address, "Chord.Notify", req, &notRes); err != nil {
		return fmt.Errorf("notify via %s: %w", successor.Address, err)
	}

	return nil
}

func (node *Node) HandleFixFingers() error {
	node.next++
	if node.next > RING_SIZE_EXPONENT {
		node.next = 1
	}
	offset := new(big.Int).Lsh(big.NewInt(1), uint(node.next-1))
	target := new(big.Int).Add(node.SelfRef.ID, offset)
	ringSize := new(big.Int).Lsh(big.NewInt(1), RING_SIZE_EXPONENT)
	target.Mod(target, ringSize)

	found, successor := node.FindSuccessor(target)
	if found {
		node.FingerTable[node.next] = successor
	}
	return nil
}

func (node *Node) HandleCheckPredecessor() {
	if node.Predecessor == nil {
		return
	}
	var res GetIDResponse
	if err := node.call(node.Predecessor.Address, "Chord.GetID", EmptyRequest{}, &res); err != nil {
		node.Predecessor = nil
	}
}

func (node *Node) HandleNotify(candidate *NodeRef) {
	if node.Predecessor == nil || checkIfInRange(candidate.ID, node.Predecessor.ID, node.SelfRef.ID) {
		node.Predecessor = candidate
	}
}
