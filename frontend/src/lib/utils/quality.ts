import * as CommunityAPI from '../../../bindings/gamevault/communityapi';

export { pickSources } from './qualityCatalog';
export {
  formatRating,
  formatTraitLabel,
  formatVotesCount,
  isNegativeTrait,
  isVoteTarget,
  QUALITY_MEASURE_LABELS,
  QUALITY_NOTICE_LABELS
} from './qualityFormat';

export type Author = {
  Stars: number;
  Count: number;
  People: number;
  Status: string;
};

export type Score = {
  Stars: number;
  Count: number;
  Distribution: number[];
  Traits: Record<string, number>;
  Reviews: number;
  Updated: number;
  Version: string;
  Hash: string;
  Author: Author;
  Quality: number;
  Rank: number;
  Online: number;
};

export type Item = {
  Key: string;
  Kind: string;
  Actor: string;
  Name: string;
  Text: string;
  Evidence: string;
  Target: string;
  Mention: string;
  Action: string;
  Subject: string;
  First: string;
  Share: string;
  Hash: string;
  Stars: number;
  Traits: string[] | null;
  Time: number;
  Rev: number;
  Hidden: boolean;
};

export type QualityPolicy = {
  Formed: number;
  Trusted: number;
  Minimum: number;
  Extra: string[] | null;
};

export type QualityRights = {
  OK: boolean;
  Complete: boolean;
  Percent: number;
};

export type Snapshot = {
  Me: string;
  Owner: boolean;
  Moderator: boolean;
  Policy: QualityPolicy;
  Traits: string[];
  Muted: string[] | null;
  Scores: Record<string, Score>;
  Authors: Record<string, Author>;
  Versions: Score[];
  Items: Item[];
  Rights: QualityRights;
  ActiveRoom: string;
};

export async function quality(room: string, share = '', hash = ''): Promise<Snapshot> {
  const snapshot: Snapshot = JSON.parse(await CommunityAPI.CommunityQuality(room, share, hash));
  snapshot.Items ??= [];
  snapshot.Versions ??= [];
  return snapshot;
}

export function qualityAction(
  Room: string,
  Kind: string,
  fields: Record<string, unknown> = {}
) {
  return CommunityAPI.CommunityQualityAction(JSON.stringify({ Room, Kind, ...fields }));
}
