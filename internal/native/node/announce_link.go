package node

import (
	"strings"
	"time"

	"github.com/w1jar/nodespot/internal/native/mode"
	"github.com/w1jar/nodespot/internal/native/prompts"
)

// Link announcements are for an analog (sound-chip) radio only; on an MMDVM
// hat they never play. After a link or an unlink the radio, or a schedule,
// asked for, the node says where it is linked ("linked to talkgroup 9 1",
// "unlinked") in the same voice as the mode name, under the same setting
// (the dial plan's Announce). A link made from the web app's Connect is never
// announced. After a mode switch the clip is the mode's name and then the
// link, as one clip.

// linkWait is how long a link that is still being made is waited for before
// the announcement says the mode's name only. A variable for tests.
var linkWait = 10 * time.Second

// charWords turns the digits and letters of s into word tokens, skipping
// every other character.
func charWords(s string) []string {
	var out []string
	for _, c := range strings.ToLower(s) {
		if c >= '0' && c <= '9' || c >= 'a' && c <= 'z' {
			out = append(out, string(c))
		}
	}
	return out
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// LinkWords is the sentence for mode name linked to target t, as word tokens
// for prompts.Compose; nil when the target has nothing that can be said (a
// reflector with a name instead of a number, a private call, a node that is a
// callsign). Pure.
//
//	DMR networks, P25   linked to talkgroup 9 1
//	YSF, NXDN           linked to reflector 1 2 3 4 5
//	ASL, EchoLink       linked to node 1 9 9 7
//	M17                 linked to reflector M17 X X X module B
func LinkWords(name string, t *mode.Target) []string {
	if t == nil || t.Incoming || t.App {
		return nil
	}
	var kind string
	var rest []string
	switch mode.BaseOf(name) {
	case mode.BM, mode.TGIF, mode.Beacon, mode.DMR, mode.P25:
		if t.Private || !allDigits(t.ID) {
			return nil
		}
		kind, rest = prompts.WordTalkgroup, charWords(t.ID)
	case mode.YSF, mode.NXDN:
		id := t.ID
		if mode.BaseOf(name) == mode.YSF {
			id, _ = mode.SplitDGID(id)
		}
		if !allDigits(id) {
			return nil
		}
		kind, rest = prompts.WordReflector, charWords(id)
	case mode.AllStar, mode.EchoLink:
		if !allDigits(t.ID) {
			return nil
		}
		kind, rest = prompts.WordNode, charWords(t.ID)
	case mode.M17:
		f := strings.Fields(t.ID)
		if len(f) == 0 {
			return nil
		}
		des := strings.TrimPrefix(strings.ToUpper(f[0]), "M17-")
		ids := charWords(des)
		if len(ids) == 0 {
			return nil
		}
		kind, rest = prompts.WordReflector, append([]string{prompts.WordM17}, ids...)
		if len(f) > 1 {
			if m := charWords(f[1]); len(m) == 1 {
				rest = append(rest, prompts.WordModule, m[0])
			}
		}
	default:
		return nil
	}
	if len(rest) == 0 {
		return nil
	}
	out := append([]string{prompts.WordLinkedTo, kind}, rest...)
	return out
}

// UnlinkWords is the sentence after an unlink.
func UnlinkWords() []string { return []string{prompts.WordUnlinked} }

// announceUnlinked says "unlinked" for mode in (and its name first with
// withMode). Like announceSwitch it never blocks; r is where a radio is
// answered.
func (e *Engine) announceUnlinked(in *instance, withMode bool, r *radioReply) bool {
	if e.hatRadio() {
		if withMode {
			return e.announceSwitch(in.name, r)
		}
		return false
	}
	toks := UnlinkWords()
	name := "unlink:" + in.name
	if withMode {
		toks, name = append([]string{prompts.ModePrefix + in.name}, toks...), in.name
	}
	return e.speak(name, toks, r)
}

// announceLinked says where mode in is linked now, once the link is made
// (withMode: after its name, as one clip). The mode's name alone is said when
// nothing is linked, the target cannot be said or the link does not come up
// within linkWait; with no name asked for, nothing is then. With r set (a
// switch from a DMR radio) the call blocks until the clip is sent, in the
// caller's own goroutine; otherwise a link still in progress is waited for on
// another goroutine. The result is as announceSwitch's.
func (e *Engine) announceLinked(in *instance, withMode bool, r *radioReply) bool {
	return e.announceLinkedTo(in, in.m.Status().Target, withMode, r)
}

// linkState is the state of the link to target id in st (the slot that holds
// it, on a mode with a tune per slot); ok is false when id is not linked.
func linkState(st mode.Status, id string) (mode.State, bool) {
	for _, ss := range st.Slots {
		if ss.Target != nil && ss.Target.ID == id {
			return ss.State, true
		}
	}
	if st.Target != nil && st.Target.ID == id {
		return st.State, true
	}
	return "", false
}

// announceLinkedTo is announceLinked for target t of the mode.
func (e *Engine) announceLinkedTo(in *instance, t *mode.Target, withMode bool, r *radioReply) bool {
	if !e.announceOn() {
		return false
	}
	if e.hatRadio() {
		// The hat's display shows the talkgroup: the mode's name only.
		if withMode {
			return e.announceSwitch(in.name, r)
		}
		return false
	}
	st := in.m.Status()
	words := LinkWords(in.name, t)
	speakMode := func() bool {
		if withMode {
			return e.announceSwitch(in.name, r)
		}
		return false
	}
	if len(words) == 0 {
		return speakMode()
	}
	say := func(ok bool) bool {
		if !ok {
			return speakMode()
		}
		toks, name := words, "link:"+in.name
		if withMode {
			toks, name = append([]string{prompts.ModePrefix + in.name}, words...), in.name
		}
		return e.speak(name, toks, r)
	}
	state, _ := linkState(st, t.ID)
	switch state {
	case mode.StateConnected:
		return say(true)
	case mode.StateConnecting, mode.StateStarting:
		id := t.ID
		if r != nil {
			return say(e.waitLinked(in, id))
		}
		e.wg.Add(1)
		go func() {
			defer e.wg.Done()
			say(e.waitLinked(in, id))
		}()
		return false
	}
	return speakMode()
}

// waitLinked waits up to linkWait for mode in to be linked to target id. It
// gives up when the link fails, the target changes or the node stops.
func (e *Engine) waitLinked(in *instance, id string) bool {
	deadline := time.Now().Add(linkWait)
	for {
		state, ok := linkState(in.m.Status(), id)
		if !ok {
			return false
		}
		switch state {
		case mode.StateConnected:
			return true
		case mode.StateConnecting, mode.StateStarting:
		default:
			return false
		}
		if time.Now().After(deadline) {
			return false
		}
		select {
		case <-e.ctx.Done():
			return false
		case <-time.After(100 * time.Millisecond):
		}
	}
}
