import type { ShareFileEntry } from '../types/community';

export interface FileTreeNode {
  id: string;
  name: string;
  isDir: boolean;
  size: number;
  fileCount: number;
  children?: FileTreeNode[];
}

export interface FlatTreeRow {
  id: string;
  name: string;
  path: string;
  isDir: boolean;
  depth: number;
  size: number;
  fileCount: number;
  isExpanded: boolean;
  hasChildren: boolean;
}

const naturalCollator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' });

function compareNodes(a: FileTreeNode, b: FileTreeNode): number {
  if (a.isDir !== b.isDir) return a.isDir ? -1 : 1;
  return naturalCollator.compare(a.name, b.name);
}

/**
 * Builds an O(N) directory tree from flat relative paths, aggregating directory
 * sizes and file counts and sorting directories before files with natural ordering.
 */
export function buildShareFileTree(files: ShareFileEntry[]): FileTreeNode {
  const root: FileTreeNode = {
    id: '',
    name: '',
    isDir: true,
    size: 0,
    fileCount: 0,
    children: []
  };
  const dirMaps = new Map<FileTreeNode, Map<string, FileTreeNode>>();
  dirMaps.set(root, new Map());

  for (let i = 0; i < files.length; i++) {
    const entry = files[i];
    const raw = (entry.relPath || '').replace(/\\/g, '/').replace(/^\/+/, '');
    if (!raw) continue;
    const parts = raw.split('/').filter(Boolean);
    if (parts.length === 0) continue;

    const fileSize = entry.size || 0;
    let cur = root;
    cur.size += fileSize;
    cur.fileCount += 1;

    let pathPrefix = '';
    for (let j = 0; j < parts.length - 1; j++) {
      const seg = parts[j];
      pathPrefix = pathPrefix ? `${pathPrefix}/${seg}` : seg;
      let childMap = dirMaps.get(cur)!;
      let nextDir = childMap.get(seg);
      if (!nextDir) {
        nextDir = {
          id: pathPrefix,
          name: seg,
          isDir: true,
          size: 0,
          fileCount: 0,
          children: []
        };
        childMap.set(seg, nextDir);
        cur.children!.push(nextDir);
        dirMaps.set(nextDir, new Map());
      }
      nextDir.size += fileSize;
      nextDir.fileCount += 1;
      cur = nextDir;
    }

    const fileName = parts[parts.length - 1];
    const filePath = pathPrefix ? `${pathPrefix}/${fileName}` : fileName;
    cur.children!.push({
      id: `f:${filePath}`,
      name: fileName,
      isDir: false,
      size: fileSize,
      fileCount: 1
    });
  }

  // Iterative sort of all directory nodes to avoid call-stack limits on deep trees.
  const stack: FileTreeNode[] = [root];
  while (stack.length > 0) {
    const node = stack.pop()!;
    const kids = node.children;
    if (!kids || kids.length === 0) continue;
    kids.sort(compareNodes);
    for (let i = 0; i < kids.length; i++) {
      if (kids[i].isDir) stack.push(kids[i]);
    }
  }

  return root;
}

/**
 * Flattens visible nodes in exact DFS display order using an iterative stack.
 */
export function flattenVisibleTree(root: FileTreeNode, expanded: Set<string>): FlatTreeRow[] {
  const rows: FlatTreeRow[] = [];
  const rootKids = root.children;
  if (!rootKids || rootKids.length === 0) return rows;

  const stack: Array<{ node: FileTreeNode; depth: number }> = [];
  for (let i = rootKids.length - 1; i >= 0; i--) {
    stack.push({ node: rootKids[i], depth: 0 });
  }

  while (stack.length > 0) {
    const { node, depth } = stack.pop()!;
    const hasChildren = Boolean(node.isDir && node.children && node.children.length > 0);
    const isExpanded = node.isDir && expanded.has(node.id);
    rows.push({
      id: node.id,
      name: node.name,
      path: node.isDir ? node.id : node.id.slice(2),
      isDir: node.isDir,
      depth,
      size: node.size,
      fileCount: node.fileCount,
      isExpanded,
      hasChildren
    });

    if (isExpanded && node.children) {
      for (let i = node.children.length - 1; i >= 0; i--) {
        stack.push({ node: node.children[i], depth: depth + 1 });
      }
    }
  }

  return rows;
}

/**
 * Returns every directory ID in the tree (for expand all / collapse all).
 */
export function collectAllDirIds(root: FileTreeNode): string[] {
  const ids: string[] = [];
  const stack: FileTreeNode[] = root.children ? [...root.children] : [];
  while (stack.length > 0) {
    const node = stack.pop()!;
    if (!node.isDir) continue;
    ids.push(node.id);
    if (node.children) {
      for (let i = 0; i < node.children.length; i++) {
        if (node.children[i].isDir) stack.push(node.children[i]);
      }
    }
  }
  return ids;
}

/**
 * Starts collapsed, except when the share wraps everything in a single root folder.
 */
export function defaultExpandedDirs(root: FileTreeNode): Set<string> {
  const kids = root.children;
  if (kids && kids.length === 1 && kids[0].isDir) {
    return new Set([kids[0].id]);
  }
  return new Set();
}
