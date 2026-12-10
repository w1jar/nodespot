// The mode settings popup (ModeSettingsDialog): one state, opened from the Dashboard's mode row (Edit), the tuner's gear, the alerts and #/?mode=<mode>.
export const modeSettings = $state({ open: false, mode: '' });
export function openModeSettings(mode: string) { if (!mode) return; modeSettings.mode = mode; modeSettings.open = true; }
