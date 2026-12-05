package chord

import (
	"errors"
	"math/big"
	"net"
	"net/rpc"
	"time"
)

type ChordRPC struct {
	node *Node
}

// NewChordRPC returns the RPC service for node.
func NewChordRPC(node *Node) *ChordRPC {
	return &ChordRPC{node: node}
}

type EmptyRequest struct{}

type PredecessorReply struct {
	Predecessor *NodeRef
}

type FindSuccessorRequest struct {
	ID ID
}

type FindSuccessorResponse struct {
	Found    bool
	NextNode *NodeRef
}

type GetIDResponse struct {
	ID ID
}

func (service *ChordRPC) FindSuccessor(
	req FindSuccessorRequest, reply *FindSuccessorResponse,
) error {
	if req.ID == nil {
		return errors.New("find successor requires an ID")
	}
	reply.Found, reply.NextNode = service.node.FindSuccessor(req.ID)
	if reply.NextNode == nil {
		return errors.New("no successor available")
	}
	return nil
}

func (service *ChordRPC) GetID(_ EmptyRequest, reply *GetIDResponse) error {
	service.node.mu.Lock()
	defer service.node.mu.Unlock()

	self := service.node.SelfRef
	if self == nil || self.ID == nil {
		return errors.New("node ID unavailable")
	}
	reply.ID = new(big.Int).Set(self.ID)
	return nil
}

func (service *ChordRPC) GetPredecessor(_ EmptyRequest, reply *PredecessorReply) error {
	service.node.mu.Lock()
	defer service.node.mu.Unlock()

	reply.Predecessor = service.node.Predecessor.clone()
	return nil
}

func (node *Node) call(address string, method string, request interface{}, reply interface{}) error {
	deadline := time.Now().Add(node.Config.RPCTimeout)
	dialer := net.Dialer{Deadline: deadline}

	conn, err := dialer.Dial("tcp", address)
	if err != nil {
		return err
	}

	client := rpc.NewClient(conn)
	defer client.Close()

	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}
	return client.Call(method, request, reply)
}
