// Only a successful fresh check can supply a replacement. Keep any later edits, including undo.
export function harAddress(info, before, now) {
  if (!info?.recheck || !info.page || before.mode !== 'site' || now.mode !== 'site') return null;
  return before.value === now.value && before.edits === now.edits ? info.page : null;
}
