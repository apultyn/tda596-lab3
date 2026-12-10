package chord

import (
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/rpc"
	"path/filepath"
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

	fileMu  sync.Mutex
	fileDir string
}

func (node *Node) Listen(address string, port string) error {
	listener, err := net.Listen("tcp", net.JoinHostPort(address, port))
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	defer listener.Close()
	return node.serve(listener)
}

func (node *Node) serve(listener net.Listener) error {
	server := rpc.NewServer()
	if err := server.RegisterName("Chord", NewChordRPC(node)); err != nil {
		return fmt.Errorf("register Chord RPC: %w", err)
	}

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
	if successor.ID.Cmp(node.SelfRef.ID) == 0 {
		return nil, fmt.Errorf("join Chord: identifier %040x already belongs to %s", successor.ID, successor.Address)
	}
	node.Successors[0] = successor
	return node, nil
}

func initNode(config *ChordConfig) *Node {
	id := new(big.Int).SetBytes([]byte(config.ID))
	return &Node{
		SelfRef:     &NodeRef{Address: net.JoinHostPort(config.BindAddress, config.BindPort), ID: id},
		Successors:  make([]*NodeRef, config.SuccessorCount),
		FingerTable: make([]*NodeRef, FINGER_TABLE_SIZE),
		Config:      config,
		fileDir:     filepath.Join("chord-data", fmt.Sprintf("%040x", id)),
	}
}

func (node *Node) FindSuccessor(id ID) (bool, *NodeRef) {
	node.mu.Lock()
	defer node.mu.Unlock()

	return node.findSuccessor(id)
}

// findSuccessor reads the routing tables with node.mu held.
func (node *Node) findSuccessor(id ID) (bool, *NodeRef) {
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

func (node *Node) Stabilize() error {
	succList := make([]*NodeRef, 0, node.Config.SuccessorCount)
	node.mu.Lock()
	for i := range node.Successors {
		succList = append(succList, node.Successors[i].clone())
	}

	node.mu.Unlock()
	var liveSuccessor *NodeRef
	var succPred *NodeRef
	var remoteSuccList []*NodeRef
	liveAccess := false
	change := false

	// loop through successors until first live
	for i, candidate := range succList {
		// edge case e.g the initial node
		if candidate.Address == node.SelfRef.Address {
			node.mu.Lock()
			if node.Predecessor.isComplete() {
				succPred = node.Predecessor.clone()
			} else {
				return nil
			}
			for i := range node.Successors {
				remoteSuccList = append(succList, node.Successors[i].clone())
			}
			liveSuccessor = candidate.clone()
			liveAccess = true
			change = (i == 0)
			node.mu.Unlock()

			break
		}

		var e EmptyRequest
		var neighborResp GetNeighborsResponse
		// Try to acquire closest successors predecessor and successorlist
		if err := node.call(candidate.Address, "Chord.GetNeigbors", &e, &neighborResp); err == nil {
			liveSuccessor = candidate.clone()
			liveAccess = true
			change = (i == 0)
			succPred = neighborResp.Predecessor
			remoteSuccList = neighborResp.Successors

			break
		}

	}

	// if all successors failed, revert to self reference
	if !liveAccess {
		node.mu.Lock()
		for i := range node.Config.SuccessorCount {
			node.Successors[i] = node.SelfRef
		}
		for i := range FINGER_TABLE_SIZE - 1 {
			node.FingerTable[i+1] = node.SelfRef
		}
		node.mu.Unlock()
		return errors.New("All successors failed, set to self reference")
	}

	// check if Successors own predecessor is a viable successor to the node
	if succPred.isComplete() && checkIfInRange(succPred.ID, node.SelfRef.ID, liveSuccessor.ID) {
		var e EmptyRequest
		var neighborResp GetNeighborsResponse
		// Try to acquire the new closest successors predecessor and successorlist
		if err := node.call(succPred.Address, "Chord.GetNeigbors", &e, &neighborResp); err == nil {
			remoteSuccList = neighborResp.Successors
			liveSuccessor = succPred
			succPred = neighborResp.Predecessor
			change = true
		}
	}

	// update successor list
	if change {
		node.mu.Lock()
		copy(node.Successors[1:], remoteSuccList)
		node.Successors[0] = liveSuccessor
		node.mu.Unlock()
	}

	if !succPred.isComplete() || succPred.Address != node.SelfRef.Address {
		node.HandleNotify(liveSuccessor)
	}

	return nil
}

func (node *Node) HandleStabilize() error {
	node.mu.Lock()
	successor := node.Successors[0]
	node.mu.Unlock()

	var getPredRes GetPredecessorResponse
	if err := node.call(successor.Address, "Chord.GetPredecessor", &EmptyRequest{}, &getPredRes); err != nil {
		return fmt.Errorf("find predecessor via %s: %w", successor.Address, err)
	}
	successorPredecessor := getPredRes.Predecessor

	if successorPredecessor != nil && checkIfInRange(successorPredecessor.ID, node.SelfRef.ID, successor.ID) {
		node.mu.Lock()
		copy(node.Successors[1:], node.Successors)
		node.Successors[0] = successorPredecessor
		node.mu.Unlock()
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
	node.mu.Lock()
	defer node.mu.Unlock()

	node.next++
	if node.next > RING_SIZE_EXPONENT {
		node.next = 1
	}
	offset := new(big.Int).Lsh(big.NewInt(1), uint(node.next-1))
	target := new(big.Int).Add(node.SelfRef.ID, offset)
	ringSize := new(big.Int).Lsh(big.NewInt(1), RING_SIZE_EXPONENT)
	target.Mod(target, ringSize)

	found, successor := node.findSuccessor(target)
	if found {
		node.FingerTable[node.next] = successor
	}
	return nil
}

func (node *Node) HandleCheckPredecessor() {
	node.mu.Lock()
	predecessor := node.Predecessor
	node.mu.Unlock()
	if predecessor == nil {
		return
	}
	var res GetIDResponse
	if err := node.call(predecessor.Address, "Chord.GetID", EmptyRequest{}, &res); err != nil {
		node.fileMu.Lock()
		defer node.fileMu.Unlock()
		node.mu.Lock()
		defer node.mu.Unlock()
		if node.Predecessor == predecessor {
			node.Predecessor = nil
		}
	}
}

func (node *Node) HandleNotify(candidate *NodeRef) error {
	if !candidate.isComplete() || !node.SelfRef.isComplete() {
		return errors.New("notify requires complete node references")
	}
	isSelf := candidate.ID.Cmp(node.SelfRef.ID) == 0
	if isSelf && candidate.Address != node.SelfRef.Address {
		return errors.New("notify candidate has the same identifier as this node")
	}

	// Serialize file requests with the handoff so writes cannot land on the
	// old owner between copying the files and publishing the new predecessor.
	node.fileMu.Lock()
	defer node.fileMu.Unlock()

	node.mu.Lock()
	previous := node.Predecessor
	node.mu.Unlock()

	if previous != nil && (isSelf || !checkIfInRange(candidate.ID, previous.ID, node.SelfRef.ID)) {
		return nil
	}

	var transferred []string
	if !isSelf {
		start := node.SelfRef.ID
		if previous != nil {
			start = previous.ID
		}
		var err error
		transferred, err = node.copyFilesTo(candidate, start)
		if err != nil {
			return err
		}
	}

	node.mu.Lock()
	node.Predecessor = candidate.clone()
	node.mu.Unlock()

	if err := node.removeTransferredFiles(transferred); err != nil {
		return fmt.Errorf("clean up files transferred to %s: %w", candidate.Address, err)
	}
	return nil
}
