package chord

import (
	"io"
)

func Run(args []string, stderr io.Writer) error {
	chordConfig, err := ParseConfig(args, stderr)
	if err != nil {
		return err
	}

	if err := chordConfig.Validate(); err != nil {
		return err
	}

	if chordConfig.JoinAddress == "" {
		// new chord
		node, err := Create(chordConfig)
		if err != nil {
			return err
		}
		node.Listen(chordConfig.BindAddress, chordConfig.BindPort)
	}

	return nil
}
