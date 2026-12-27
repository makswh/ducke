import * as API from '../../../bindings/gamevault/app';
export {pickSources} from './qualityCatalog';

export type Author = {Stars:number; Count:number; People:number; Status:string};
export type Score = {Stars:number; Count:number; Distribution:number[]; Traits:Record<string,number>; Reviews:number; Updated:number; Version:string; Hash:string; Author:Author; Quality:number; Rank:number; Online:number};
export type Item = {Key:string; Kind:string; Actor:string; Name:string; Text:string; Evidence:string; Target:string; Mention:string; Action:string; Subject:string; First:string; Share:string; Hash:string; Stars:number; Traits:string[]|null; Time:number; Rev:number; Hidden:boolean};
export type Snapshot = {Me:string; Owner:boolean; Moderator:boolean; Policy:{Formed:number;Trusted:number;Minimum:number;Extra:string[]|null}; Traits:string[]; Muted:string[]|null; Scores:Record<string,Score>; Authors:Record<string,Author>; Versions:Score[]; Items:Item[]; Rights:{OK:boolean; Complete:boolean; Percent:number}; ActiveRoom:string};

export async function quality(room:string,share='',hash=''):Promise<Snapshot>{
 const v=JSON.parse(await API.CommunityQuality(room,share,hash));
 v.Items??=[]; v.Versions??=[]; return v;
}
export function qualityAction(Room:string, Kind:string, fields:Record<string,unknown>={}){
 return API.CommunityQualityAction(JSON.stringify({Room,Kind,...fields}));
}
