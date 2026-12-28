// Package blockkit parses Slack Block Kit blocks and turns rich text back
// into mrkdwn or plain text.
package blockkit

import (
	"github.com/luoxiu/slk/internal/core/blocks"
)

// The Block Kit data types live in internal/core/blocks.
type (
	Block            = blocks.Block
	SectionBlock     = blocks.SectionBlock
	HeaderBlock      = blocks.HeaderBlock
	ContextBlock     = blocks.ContextBlock
	ContextElement   = blocks.ContextElement
	DividerBlock     = blocks.DividerBlock
	ImageBlock       = blocks.ImageBlock
	ActionsBlock     = blocks.ActionsBlock
	InputBlock       = blocks.InputBlock
	UnknownBlock     = blocks.UnknownBlock
	RichTextBlock    = blocks.RichTextBlock
	TableBlock       = blocks.TableBlock
	AccessoryElement = blocks.AccessoryElement
	ImageAccessory   = blocks.ImageAccessory
	LabelAccessory   = blocks.LabelAccessory
	ActionElement    = blocks.ActionElement

	ActionConfirm = blocks.ActionConfirm
)
