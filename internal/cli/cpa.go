package cli

import (
	"context"
	"fmt"

	"github.com/andreeyka/agygate/internal/credentials"
)

func (cmd command) exportProxy(output string, printStdout, force bool) error {
	ctx := context.Background()
	if output != "" {
		if _, err := credentials.MayReplaceDestination(output, force); err != nil {
			return err
		}
	}
	login, err := cmd.client.Login(ctx, cmd.token, cmd.now)
	if err != nil {
		return err
	}
	projectID, err := cmd.client.ProjectID(ctx, login.Token.AccessToken)
	if err != nil {
		return err
	}
	data, err := credentials.Marshal(credentials.Proxy(login, projectID))
	if err != nil {
		return err
	}
	if printStdout {
		_, err = cmd.stdout.Write(data)
		return err
	}
	if output == "" {
		output, err = credentials.FileName(login.Email)
		if err != nil {
			return err
		}
	}
	destination, err := credentials.WriteCredential(data, output, force)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(cmd.stderr, "Saved CLIProxyAPI credentials for %s to %s.\n", login.Email, destination)
	return err
}
