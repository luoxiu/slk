package core

// SubtypeHuddleThread is the message subtype Slack gives the message that
// announces a huddle starting.
const SubtypeHuddleThread = "huddle_thread"

// IsSystemNoticeSubtype reports whether subtype is a system message --
// join/leave, a huddle starting (SubtypeHuddleThread), a canvas update
// (tabbed_canvas_updated) -- as opposed to an authored chat message.
//
// internal/slack delivers one like an ordinary message and keeps its
// subtype, also when it is edited.
func IsSystemNoticeSubtype(subtype string) bool {
	switch subtype {
	case "channel_join", "channel_leave", "group_join", "group_leave",
		SubtypeHuddleThread, "tabbed_canvas_updated":
		return true
	}
	return false
}
