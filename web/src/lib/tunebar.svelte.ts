// The TS1/TS2 switch of the Tune dialog sits in the dialog's heading (Tuner), but what it shows (the selected slot, the rows per slot, a dot for a slot that is
// linked or has a call) is known to the ModePanel in the body. The panel publishes it here; the heading reads it. The selection itself is a bindable prop.
export const tuneBar = $state({ shown: false, slot: 2 as 1 | 2, counts: [0, 0] as [number, number], dots: [false, false] as [boolean, boolean], busy: false });
