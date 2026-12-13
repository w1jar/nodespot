import { STATICS_MAX, staticsHead, type StaticsFit } from './tglist.ts';

/** The most statics (STATICS_MAX down to 1) whose title `fits` the width; 1 when none does. */
export function fitCount(fit: StaticsFit, fits: (text: string) => boolean): number {
  for (let n = Math.min(STATICS_MAX, fit.tgs.length); n > 1; n--) if (fits(staticsHead(fit, n))) return n;
  return 1;
}

/** The width of `text` in the font of `el`, measured on a canvas (no DOM change). */
let canvas: CanvasRenderingContext2D | null | undefined;
export function textWidth(el: HTMLElement, text: string): number {
  const ctx = (canvas ??= document.createElement('canvas').getContext('2d'));
  if (!ctx) return 0;
  const cs = getComputedStyle(el);
  ctx.font = `${cs.fontStyle} ${cs.fontWeight} ${cs.fontSize} ${cs.fontFamily}`;
  const ls = parseFloat(cs.letterSpacing) || 0;
  return ctx.measureText(text).width + ls * text.length;
}
