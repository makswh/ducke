import { describe, it, expect } from 'vitest';
import { buildShareFileTree, flattenVisibleTree, collectAllDirIds } from './shareFileTree';

describe('shareFileTree', () => {
  it('builds sorted tree with aggregated directory sizes and counts', () => {
    const root = buildShareFileTree([
      { relPath: 'root/bin/game.exe', size: 1000 } as any,
      { relPath: 'root/readme.txt', size: 200 } as any,
      { relPath: 'root/bin/data2.pak', size: 300 } as any,
      { relPath: 'root/bin/data10.pak', size: 400 } as any
    ]);

    expect(root.size).toBe(1900);
    expect(root.fileCount).toBe(4);
    expect(collectAllDirIds(root).sort()).toEqual(['root', 'root/bin']);

    // Collapsed view shows only top-level directory
    expect(flattenVisibleTree(root, new Set()).map((r) => r.name)).toEqual(['root']);

    // Expanded view puts directories before files and uses natural numeric sort
    const expanded = new Set(['root', 'root/bin']);
    expect(flattenVisibleTree(root, expanded).map((r) => r.name)).toEqual([
      'root',
      'bin',
      'data2.pak',
      'data10.pak',
      'game.exe',
      'readme.txt'
    ]);
  });
});
