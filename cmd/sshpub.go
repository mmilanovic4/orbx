package cmd

import (
	"errors"
	"fmt"

	"github.com/mmilanovic4/orbx/internal/encodingutil"
	"github.com/mmilanovic4/orbx/internal/sshutil"
	"github.com/mmilanovic4/orbx/internal/sysutil"

	"github.com/spf13/cobra"
)

var sshpubCmd = &cobra.Command{
	Use:     "sshpub",
	Short:   "Derive the public SSH key from a private key",
	GroupID: "network",
	// the private key is never accepted as an argument, it would end up in
	// shell history
	Args: func(cmd *cobra.Command, args []string) error {
		if len(args) > 0 {
			return fmt.Errorf("sshpub takes no arguments, the private key would end up in shell history: use --file (e.g. --file ~/.ssh/id_ed25519) or pipe it to stdin")
		}
		return nil
	},
	RunE: func(cmd *cobra.Command, args []string) error {
		inputFile, _ := cmd.Flags().GetString("file")
		outFile, _ := cmd.Flags().GetString("out")
		comment, _ := cmd.Flags().GetString("comment")
		fingerprint, _ := cmd.Flags().GetBool("fingerprint")

		keyData, err := encodingutil.GetInputData("", inputFile)
		if errors.Is(err, encodingutil.ErrNoInput) {
			return fmt.Errorf("no private key provided: pass --file (e.g. --file ~/.ssh/id_ed25519) or pipe the key to stdin")
		}
		if err != nil {
			return fmt.Errorf("failed to read private key: %w", err)
		}
		defer clear(keyData)

		signer, err := sshutil.ParsePrivateKey(keyData, sshutil.PromptPassphrase)
		if err != nil {
			return err
		}
		pub := signer.PublicKey()

		var output string
		if fingerprint {
			output = sshutil.Fingerprint(pub)
		} else {
			output, err = sshutil.AuthorizedKey(pub, comment)
			if err != nil {
				return fmt.Errorf("invalid comment: %w", err)
			}
		}

		if outFile != "" {
			// a public key is not secret, 0644 like ssh-keygen's .pub files
			if err := sysutil.WriteFile(outFile, []byte(output+"\n")); err != nil {
				return fmt.Errorf("failed to write output file: %w", err)
			}
			fmt.Printf("Saved to %s\n", outFile)
			return nil
		}

		fmt.Println(output)
		return nil
	},
}

func init() {
	rootCmd.AddCommand(sshpubCmd)

	sshpubCmd.Flags().String("file", "", "Private key file (optional, reads stdin otherwise)")
	sshpubCmd.Flags().String("out", "", "Output file instead of stdout (optional)")
	sshpubCmd.Flags().String("comment", "", "Comment appended to the key line, e.g. me@mac (optional)")
	sshpubCmd.Flags().Bool("fingerprint", false, "Print the SHA256 fingerprint instead of the key")
	sshpubCmd.MarkFlagsMutuallyExclusive("fingerprint", "comment")
}
