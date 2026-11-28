// Stand-in for @docusaurus/theme-common: the editor only asks which colour
// mode is active, so follow the system setting.
export function useColorMode() {
  const dark =
    typeof window !== 'undefined' &&
    window.matchMedia &&
    window.matchMedia('(prefers-color-scheme: dark)').matches
  return { colorMode: dark ? 'dark' : 'light', setColorMode: () => {} }
}
