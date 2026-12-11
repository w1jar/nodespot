/** The row to focus after `removed` leaves `names`: the next one, else the previous one; '' when the list is then empty. */
export function focusAfterRemove(names: readonly string[], removed: string): string {
  const i = names.indexOf(removed);
  const rest = names.filter((n) => n !== removed);
  if (!rest.length) return '';
  return rest[Math.min(Math.max(i, 0), rest.length - 1)];
}
