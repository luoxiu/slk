// Package ids declares named string types for Slack's identifiers, so
// that the compiler catches a team ID passed where a channel ID belongs,
// or a thread's ts where a message's does.
package ids

// ChannelID is a Slack channel identifier (e.g. "C0123ABCD" for
// public/private channels, "D0123ABCD" for DMs, "G0123ABCD" for
// MPIMs). Used everywhere a channel is referenced by ID rather
// than display name.
type ChannelID string

// ThreadTS is a Slack message timestamp identifying the parent
// of a thread (formatted as "1234567890.123456"). Distinct from
// MessageTS because a threadTS is always the parent and is
// stable for the life of the thread, while a MessageTS may be
// any reply within a thread.
type ThreadTS string

// MessageTS is a Slack message timestamp (formatted as
// "1234567890.123456"). Identifies any individual message --
// channel-level or thread-reply. Distinct from ThreadTS to
// catch the common bug where the two are swapped (e.g. marking
// a reply as the thread parent).
type MessageTS string
