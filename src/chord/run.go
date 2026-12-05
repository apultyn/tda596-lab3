package chord

import (
	"fmt"
	"io"
	"os"
)

func Run(args []string, stderr io.Writer) error {
	chordConfig, err := ParseConfig(args, stderr)
	if err != nil {
		return err
	}

	if err := chordConfig.Validate(); err != nil {
		return err
	}

	var node *Node
	if chordConfig.JoinAddress == "" {
		node, err = CreateChord(&chordConfig)
	} else {
		node, err = JoinChord(&chordConfig)
	}
	if err != nil {
		return err
	}

	go node.HandleStabilize()
	go node.HandleFixFingers()
	go node.HandleCheckPredecessor()

	go func() {
		if err := handleCommands(os.Stdin); err != nil {
			fmt.Fprintln(stderr, err)
		}
	}()

	return node.Listen(chordConfig.BindAddress, chordConfig.BindPort)
}
