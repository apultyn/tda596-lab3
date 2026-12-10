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

type EmptyResponse struct{}

type GetPredecessorResponse struct {
	Predecessor *NodeRef
}

type GetNeighborsResponse struct {
	Predecessor *NodeRef
	Successors  []*NodeRef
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

type NotifyRequest struct {
	Candidate NodeRef // candidate for a new predecessor
}

type NotifyResponse struct {
	Err error
}

func (service *ChordRPC) Notify(req NotifyRequest, _ *NotifyResponse) error {
	return service.node.HandleNotify(&req.Candidate)
}

func (service *ChordRPC) FindSuccessor(
	req FindSuccessorRequest, res *FindSuccessorResponse,
) error {
	if req.ID == nil {
		return errors.New("find successor requires an ID")
	}
	res.Found, res.NextNode = service.node.FindSuccessor(req.ID)
	if res.NextNode == nil {
		return errors.New("no successor available")
	}
	return nil
}

func (service *ChordRPC) GetID(_ EmptyRequest, res *GetIDResponse) error {
	service.node.mu.Lock()
	defer service.node.mu.Unlock()

	self := service.node.SelfRef
	if self == nil || self.ID == nil {
		return errors.New("node ID unavailable")
	}
	res.ID = new(big.Int).Set(self.ID)
	return nil
}

func (service *ChordRPC) GetPredecessor(_ EmptyRequest, res *GetPredecessorResponse) error {
	service.node.mu.Lock()
	defer service.node.mu.Unlock()

	res.Predecessor = service.node.Predecessor.clone()
	return nil
}

func (service *ChordRPC) GetNeigbors(_ EmptyRequest, res *GetNeighborsResponse) error {
	service.node.mu.Lock()
	defer service.node.mu.Unlock()

	res.Predecessor = service.node.Predecessor.clone()
	res.Successors = make([]*NodeRef, 0, service.node.Config.SuccessorCount)
	for i := range service.node.Successors {
		res.Successors = append(res.Successors, service.node.Successors[i].clone())
	}
	return nil
}

func (node *Node) call(address string, method string, request interface{}, res interface{}) error {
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
	return client.Call(method, request, res)
}
