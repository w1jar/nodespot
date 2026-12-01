package iax2

import (
	"context"
	"net/netip"
	"testing"
)

func fuzzSeeds(f *testing.F) {
	var ies IEs
	ies.AddString(IECalledNumber, "2000")
	ies.AddString(IECallingNumber, "1999")
	ies.AddString(IEUsername, "radio")
	ies.AddU32(IEFormat, FormatULaw)
	ies.AddBytes(IECallToken, []byte("1700000000?0011223344"))
	data, _ := ies.Encode()
	var app IEs
	app.AddString(IECallingNumber, "2000")
	app.AddString(IECallingName, "tok3n")
	app.AddString(IEUsername, AppUsername)
	app.AddU32(IEFormat, FormatULaw)
	app.AddBytes(IECallToken, []byte("1700000000?0011223344"))
	appData, _ := app.Encode()
	var rep IEs
	rep.AddString(IEMD5Result, MD5Response("123456789", AppSecret))
	repData, _ := rep.Encode()
	for _, fr := range []FullFrame{
		{SrcCall: 5, Type: TypeIAX, Subclass: CmdNew, Data: data},
		{SrcCall: 5, Type: TypeIAX, Subclass: CmdNew, Data: appData},
		{SrcCall: 5, DstCall: 9, OSeq: 1, ISeq: 1, Type: TypeIAX, Subclass: CmdAuthRep, Data: repData},
		{SrcCall: 5, DstCall: 9, Type: TypeText, Data: []byte("L T2001,R2002\x00")},
		{SrcCall: 5, DstCall: 9, Type: TypeControl, Subclass: CtlRadioKey},
		{SrcCall: 5, DstCall: 9, Type: TypeVoice, Subclass: FormatULaw, Data: make([]byte, 160)},
	} {
		b, _ := fr.Append(nil)
		f.Add(b)
	}
	f.Add([]byte{0x00, 0x05, 0x00, 0x14, 0xff, 0xff})
	f.Add([]byte{0x80})
	f.Add([]byte{})
}

// FuzzDecode feeds arbitrary datagrams to the frame, element and link text
// parsers: they must never panic, nor return more than they were given.
func FuzzDecode(f *testing.F) {
	fuzzSeeds(f)
	f.Fuzz(func(t *testing.T, b []byte) {
		full, mini, err := Decode(b)
		if err != nil {
			return
		}
		if full != nil {
			if ies, err := ParseIEs(full.Data); err == nil {
				for _, ie := range ies {
					if len(ie.Data) > 255 {
						t.Fatalf("element of %d bytes", len(ie.Data))
					}
				}
				_ = ies.String(IECallingNumber)
				_, _ = ies.U32(IEFormat)
				_, _ = ies.Format()
				_ = offersULaw(ies)
			}
			_ = ParseLinkText(full.Data)
			_, _ = full.Append(nil)
		}
		if mini != nil && len(mini.Data) > len(b) {
			t.Fatal("mini frame data longer than the datagram")
		}
	})
}

// FuzzServerHandle feeds arbitrary datagrams to the listener: it must
// never panic, never create a call, and never answer with more bytes than
// it received.
func FuzzServerHandle(f *testing.F) {
	fuzzSeeds(f)
	f.Fuzz(func(t *testing.T, b []byte) {
		w := &countingWriter{}
		s := newServer(ServerConfig{
			LocalNode: "2000",
			Apps:      true,
			Resolve: func(context.Context, string) (netip.AddrPort, error) {
				return netip.AddrPort{}, ErrNodeNotFound
			},
		}, w)
		defer s.cancel()
		from := netip.MustParseAddrPort("192.0.2.7:4569")
		s.handle(b, from)
		s.handle(b, from)
		if len(s.calls) != 0 {
			t.Fatal("a datagram created a call")
		}
		if w.max > len(b) {
			t.Fatalf("answered %d bytes with %d", len(b), w.max)
		}
	})
}

type countingWriter struct{ max int }

func (w *countingWriter) WriteToUDPAddrPort(b []byte, _ netip.AddrPort) (int, error) {
	w.max = max(w.max, len(b))
	return len(b), nil
}
