package chord

import (
	"math/big"
	"net"
	"net/rpc"
	"time"
)

type ChordRPC struct {
	node *Node
}

type EmptyRequest struct{}

type PredecessorReply struct {
	Predecessor *NodeRef
}

func (service *ChordRPC) GetPredecessor(_ EmptyRequest, reply *PredecessorReply) error {
	service.node.mu.Lock()
	defer service.node.mu.Unlock()

	predecessor := service.node.Predecessor
	if predecessor == nil {
		reply.Predecessor = nil
		return nil
	}
	ref := *predecessor
	if ref.ID != nil {
		ref.ID = new(big.Int).Set(ref.ID)
	}
	reply.Predecessor = &ref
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
