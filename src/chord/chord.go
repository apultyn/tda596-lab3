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

// Information needed to indentify and contact a Chord node
type NodeRef struct {
	// Concatenation of ip and port: "<IP>:<Port>"
	Address string
	ID      ID
}

// The state of a Chord node

type Node struct {
	SelfRef     *NodeRef
	Successors  []*NodeRef
	Predecessor *NodeRef
	FingerTable []*NodeRef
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
	if err := server.RegisterName("Chord", &ChordRPC{node: node}); err != nil {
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
	// TODO: maybe it should point to itself?
	node := initNode(config)
	for i := range config.SuccessorCount {
		node.Successors[i] = node.SelfRef
	}

	for i := range FINGER_TABLE_SIZE {
		node.FingerTable[i+1] = node.SelfRef
	}

	return node, nil
}

func JoinChord(config *ChordConfig) (*Node, error) {
	node := initNode(config)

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

func handlePrintStateCmd() error { return nil }

func (node *Node) findSuccessor(id ID) (bool, *NodeRef) {
	successor := node.Successors[0]

	if checkIfInRange(id, node.SelfRef.ID, successor.ID) {
		return true, successor
	} else {
		return false, node.closestPrecedingNode(id)
	}
}

func (node *Node) closestPrecedingNode(id ID) *NodeRef {
	for i := FINGER_TABLE_SIZE - 1; i > 0; i-- {
		fingerCandidate := node.FingerTable[i]
		if checkIfInRange(id, node.SelfRef.ID, fingerCandidate.ID) {
			return fingerCandidate
		}
	}
	return node.Successors[0]
}

func (node *Node) find(id ID, start *NodeRef) (*NodeRef, error) {
	found, nextNode := false, start

	for i := 0; !found && i < SEARCH_MAX_STEPS; i++ {
		found, nextNode = false, nil // TODO, call next node (nextNode.findSuccessor(id))
	}

	if found {
		return nextNode, nil
	} else {
		return nil, errors.New("Successor not found")
	}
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

func (node *Node) HandleStabilize() error { return nil }

func (node *Node) HandleFixFingers() error { return nil }

func (node *Node) HandleCheckPredecessor() error { return nil }

func (node *Node) handleNotify(targetNode *Node) error { return nil }
