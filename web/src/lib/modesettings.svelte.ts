// The mode settings popup (ModeSettingsDialog): one state, opened from the Dashboard's mode row (Edit), the tuner's gear, the alerts and #/?mode=<mode>.
export const modeSettings = $state({ open: false, mode: '' });
export function openModeSettings(mode: string) { if (!mode) return; modeSettings.mode = mode; modeSettings.open = true; }

/** First run: the mode just added from "Add mode" that was not set up; the settings popup starts it when its settings are saved (ModeSettingsDialog). */
export const firstRun = $state({ mode: '' });
