// Icons for the landing page: 24 by 24, drawn as strokes (1.75 wide, round caps and joins) so every one has the same
// weight. Each value is a list of path data strings. They are inline and stored here; nothing is loaded from outside.
export const icons: Record<string, string[]> = {
  shield: ['M12 3l8 3v6c0 4.5-3.2 8-8 9-4.8-1-8-4.5-8-9V6z', 'M9 12l2 2 4-4'],
  record: ['M5 4h14v16H5z', 'M9 9h6', 'M9 13h6', 'M9 17h3'],
  branch: ['M6 4v12', 'M6 20a2 2 0 100-4 2 2 0 000 4z', 'M18 10a2 2 0 100-4 2 2 0 000 4z', 'M18 10c0 5-6 4-12 6'],
  key: ['M8 15a4 4 0 110-8 4 4 0 010 8z', 'M11 12h10', 'M18 12v3', 'M21 12v2'],
  package: ['M12 3l8 4.5v9L12 21l-8-4.5v-9z', 'M4 7.5l8 4.5 8-4.5', 'M12 12v9'],
  lock: ['M6 11h12v9H6z', 'M8 11V8a4 4 0 018 0v3', 'M12 15v2'],
  gift: ['M4 10h16v10H4z', 'M3 7h18v3H3z', 'M12 7v13', 'M12 7c-2-4-6-3-4 0', 'M12 7c2-4 6-3 4 0'],
  compass: ['M12 3a9 9 0 100 18 9 9 0 000-18z', 'M15 9l-2 5-5 2 2-5z'],
  book: ['M4 5h6a2 2 0 012 2v13a2 2 0 00-2-2H4z', 'M20 5h-6a2 2 0 00-2 2v13a2 2 0 012-2h6z'],
  code: ['M8 8l-5 4 5 4', 'M16 8l5 4-5 4', 'M14 5l-4 14'],
}
