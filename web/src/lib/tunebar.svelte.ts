// The TS1/TS2 switch of the Connect dialog sits in the dialog's title bar (Tuner), but what it shows (the selected slot) is known to the ModePanel in the body.
// The panel publishes it here; the title bar reads it. The selection itself is a bindable prop.
export const tuneBar = $state({ shown: false, slot: 2 as 1 | 2, busy: false });
