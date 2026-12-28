// Picking one of the signed-in workspaces and a conversation in it.

package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/luoxiu/slk/internal/config"
	slackclient "github.com/luoxiu/slk/internal/slack"
	"github.com/slack-go/slack"
)

// listWorkspaces prints the configured workspaces with their TeamID and
// Name, one per line. Useful for users who want to hand-edit per-workspace
// settings in config.toml.
func listWorkspaces() error {
	tokenDir := filepath.Join(xdgData(), "tokens")
	store := slackclient.NewTokenStore(tokenDir)
	tokens, err := store.List()
	if err != nil {
		return fmt.Errorf("list tokens: %w", err)
	}
	if len(tokens) == 0 {
		fmt.Println("No workspaces configured. Run 'slk --add-workspace' first.")
		return nil
	}
	configPath := filepath.Join(xdgConfig(), "config.toml")
	cfg, _ := config.Load(configPath) // best-effort

	// Print in the same order the rail would use, so the digit-key
	// mapping is obvious from the output.
	orderedTokens := config.OrderTokens(tokens, cfg)

	idW, slugW, nameW := len("TEAM ID"), len("SLUG"), len("NAME")
	for _, ot := range orderedTokens {
		if len(ot.Token.TeamID) > idW {
			idW = len(ot.Token.TeamID)
		}
		if len(ot.Slug) > slugW {
			slugW = len(ot.Slug)
		}
		if len(ot.Token.TeamName) > nameW {
			nameW = len(ot.Token.TeamName)
		}
	}
	fmt.Printf("%-*s  %-*s  %s\n", idW, "TEAM ID", slugW, "SLUG", "NAME")
	fmt.Printf("%s  %s  %s\n",
		strings.Repeat("-", idW),
		strings.Repeat("-", slugW),
		strings.Repeat("-", nameW))
	for _, ot := range orderedTokens {
		fmt.Printf("%-*s  %-*s  %s\n", idW, ot.Token.TeamID, slugW, ot.Slug, ot.Token.TeamName)
	}
	return nil
}

// selectToken picks the token for the requested workspace,
// matched case-insensitively against the config slug, team ID, team
// name and domain. An empty workspace is allowed only when exactly one
// workspace is configured.
func selectToken(tokens []config.OrderedToken, workspace string) (slackclient.Token, error) {
	if len(tokens) == 0 {
		return slackclient.Token{}, errors.New("no workspaces configured; run 'slk --add-workspace' first")
	}
	if workspace == "" {
		if len(tokens) == 1 {
			return tokens[0].Token, nil
		}
		return slackclient.Token{}, errors.New("--workspace is required when more than one workspace is configured; see 'slk --list-workspaces'")
	}
	for _, ot := range tokens {
		for _, candidate := range []string{ot.Slug, ot.Token.TeamID, ot.Token.TeamName, ot.Token.Domain} {
			if candidate != "" && strings.EqualFold(candidate, workspace) {
				return ot.Token, nil
			}
		}
	}
	return slackclient.Token{}, fmt.Errorf("workspace %q not found; see 'slk --list-workspaces'", workspace)
}

// findChannel matches want, a channel name (with or without a
// leading #) or a channel ID, against channels. ok is false when
// nothing matches.
func findChannel(channels []slack.Channel, want string) (slack.Channel, bool) {
	name := strings.TrimPrefix(want, "#")
	for _, ch := range channels {
		if ch.ID == want || (ch.Name != "" && strings.EqualFold(ch.Name, name)) {
			return ch, true
		}
	}
	return slack.Channel{}, false
}

// resolveChannel finds a conversation by name or ID: first among those
// the user has joined, then by asking Slack for the ID.
func resolveChannel(ctx context.Context, client *slackclient.Client, want string) (slack.Channel, error) {
	channels, err := client.GetChannels(ctx)
	if err != nil {
		return slack.Channel{}, err
	}
	if ch, ok := findChannel(channels, want); ok {
		return ch, nil
	}
	info, err := client.GetConversationInfo(ctx, want)
	if err != nil {
		return slack.Channel{}, fmt.Errorf("channel %q is not one you have joined and is not a channel ID: %w", want, err)
	}
	return *info, nil
}
