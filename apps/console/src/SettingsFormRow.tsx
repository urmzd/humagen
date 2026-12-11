/**
 * How every settings page names a setting. The row that uses them is
 * `SettingRow` in SettingsParts.tsx (DES-166); `SettingsFormRow`, the older
 * row on bare hairlines, is gone, and `consolidation-guard.test.ts` keeps it
 * from coming back.
 */

/** A setting's name: body text, as every settings page names its settings. */
export const settingName = "text-aui-base font-medium text-aui-fg";
/** The line under a setting's name: secondary text. */
export const settingHint = "text-aui-sm text-aui-muted";
