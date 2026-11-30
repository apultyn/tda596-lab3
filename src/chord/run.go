package chord

import "io"

func Run(args []string, stderr io.Writer) error {
	chordConfig, err := ParseConfig(args[:1], stderr)
	if err != nil {
		return err
	}

	if err := chordConfig.Validate(); err != nil {
		return err
	}

	return nil
}
