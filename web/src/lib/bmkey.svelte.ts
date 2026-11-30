// Shared state between the BrandMeister card and the API key block in the BrandMeister settings (Advanced).
// version: bumped when the key is saved or removed, so the card re-reads its state.
// reveal: bumped when the card asks to show the key block; pending stays true until the block has scrolled into view.
export const bmKey = $state({ version: 0, reveal: 0, pending: false });
export function bmKeyChanged() { bmKey.version++; }
export function revealBmKey() { bmKey.pending = true; bmKey.reveal++; }
