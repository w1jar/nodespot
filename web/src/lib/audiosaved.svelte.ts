// The Levels page has two parts that save the same station: the sliders and Advanced. Each says when it saved, so that the other
// reloads: a fixed level in Advanced turns a slider off, and a moved slider changes the level table.
let saves = $state({ levels: 0, advanced: 0 });
export const audioSaved = {
  /** Counts the saves of the part; read it in an effect to reload. */
  count: (part: 'levels' | 'advanced') => saves[part],
  mark(part: 'levels' | 'advanced') { saves[part]++; },
};
