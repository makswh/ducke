<script lang="ts">
  import { untrack } from 'svelte';
  import { Flag, Hash, PencilSimple, Star, UserCircle } from 'phosphor-svelte';
  import { communityStore as store } from '../../stores/community.svelte';
  import { quality, qualityAction, type Snapshot } from '../../utils/quality';
  import type { ShareDTO } from '../../types/community';

  let {share, onSource}: {share: ShareDTO; onSource?: (s: ShareDTO) => void} = $props();
  let view = $state<Snapshot>();
  let version = $state('');
  let chosen = $derived(version || share.manifestHash);
  let score = $derived(view?.Versions.find(v => v.Hash === chosen));
  let author = $derived(view?.Authors[share.ownerPeerId]);
  let items = $derived(view?.Items.filter(v => v.Hash === chosen) ?? []);
  let reviews = $derived(items.filter(i => i.Kind === 'review'));
  const vote = (actor:string) => items.find(i=>i.Actor===actor && i.Kind==='vote' && !i.Hidden);
  let trait = $state('');
  let rowLimit = $state(10);
  let text = $state('');
  let reply = $state('');
  let mention = $state('');
  let notice = $state('');
  let form = $state<'review'|'reply'|'report'|'vote'|'switch'|''>('');
  let stars = $state(0);
  let tags = $state<string[]>([]);
  let pending = $state(false);
  let alternatives = $derived(store.publications.filter(s=>s.manifestHash===share.manifestHash && s.shareId!==share.shareId));
  const title = (id:string) => store.rooms.find(r=>r.roomId===id)?.title || id.slice(0,8);
  let sources = $state<Record<string,string>>({});
  let request = 0;
  async function load() {
    const id=++request;
    try {
      const result = await quality(share.roomId,share.shareId,chosen);
      if(id===request) view=result;
    } catch(e) { if(id===request) notice=String(e); }
  }
  $effect(()=>{
    store.qualityRevision;
    chosen;
    untrack(()=>void load());
  });
  $effect(()=>{
    store.qualityRevision;
    const list=alternatives;
    let live=true;
    for(const s of list) quality(s.roomId).then(v=>{
      const q=v.Scores[s.shareId];
      if(live && q) sources[s.shareId]=(q.Count?'★ '+q.Stars.toFixed(1)+' ('+q.Count+')':'Нет оценок')+' · в сети '+q.Online;
    }).catch(()=>{});
    return ()=>{live=false};
  });
  function begin(next:typeof form, target='', name='') {
    form=next;reply=target;mention=name;notice='';
    text=next==='review' ? reviews.find(i=>i.Actor===view?.Me)?.Text??'' : '';
    if(next==='vote') {
      const old=vote(view?.Me??'');
      stars=old?.Stars??0;tags=old?.Traits?.slice()??[];
    }
  }
  async function submit(){
    if(pending||!form)return;
    pending=true;
    try {
      await qualityAction(share.roomId,form,{Share:share.shareId,Hash:chosen,Target:reply,Text:text,Mention:mention,Stars:stars,Traits:tags});
      notice=form==='report'?'Жалоба сохранена. Статус доступен в разделе «Обращения».':form==='switch'?'Смена источника запрошена':'Сохранено';
      form='';await load();
    }catch(e){notice=String(e)}finally{pending=false}
  }
  function tagLabel(s:string){return s.startsWith('+')||s.startsWith('-')?s.slice(1):s}
  function negative(s:string){const n=view?.Traits.indexOf(s)??-1;return n>=0&&n<10?n%2===1:s.startsWith('-')}
</script>

<section class="quality share-quality" aria-label="Оценки сообщества">
  <header>
    <h4>Оценки сообщества</h4>
    <span class="room" title={title(share.roomId)}><Hash size={13}/><span class="truncate">{title(share.roomId)}</span></span>
  </header>
  {#if alternatives.length}
    {#if view?.ActiveRoom===share.roomId && !view?.Scores[share.shareId]?.Online}
      <p>Нет доступных источников. Выберите другую комнату, чтобы продолжить загрузку.</p>
    {/if}
    <details>
      <summary>Выбрать другую публикацию · {alternatives.length}</summary>
      {#each alternatives as s}
        <button class="source" onclick={()=>onSource?.(s)}>{title(s.roomId)} · {s.ownerNickname} · {sources[s.shareId]??'…'}</button>
      {/each}
    </details>
  {/if}
  {#if view && score}
    {#if view.ActiveRoom && view.ActiveRoom!==share.roomId && chosen===share.manifestHash}
      <button onclick={()=>begin('switch')}>Продолжить загрузку из этой комнаты</button>
    {/if}
    {#if view.Versions.length>1}
      <select aria-label="История версий" value={chosen} onchange={e=>{version=e.currentTarget.value;form='';trait='';rowLimit=10}}>
        {#each view.Versions as v}
          <option value={v.Hash}>{v.Hash===share.manifestHash?'Текущая версия':'История'} · {v.Version||v.Hash.slice(0,8)} · {v.Count?v.Stars.toFixed(1)+' ★':'Нет оценок'}</option>
        {/each}
      </select>
    {/if}
    <div class="overview">
      <div class="stats" class:empty={!score.Count}>
        <div class="summary">
          {#if score.Count}
            <div class="rating"><Star size={21} weight="fill" class="text-amber-400"/>{score.Stars.toFixed(1).replace('.',',')} <small>из 5</small></div>
          {:else}
            <span class="empty-stars" aria-hidden="true">{#each [1,2,3,4,5] as n}<Star size={16}/>{/each}</span>
            <strong>Пока нет оценок</strong>
          {/if}
          {#if score.Count || score.Reviews}
            <small>{score.Count?'Голосов '+score.Count+' · ':''}Отзывов {score.Reviews}</small>
          {/if}
        </div>
        {#if score.Count}
          <div class="distribution">
            {#each [5,4,3,2,1] as n}
              {@const count = score.Distribution[n-1]}
              <div class="bar">
                <span>{n}</span>
                <div class="track" role="meter" aria-label={'Оценка '+n+' из 5'} aria-valuemin={0} aria-valuemax={score.Count} aria-valuenow={count}>
                  <div style:width={100*count/score.Count+'%'}></div>
                </div>
                <span>{count}</span>
              </div>
            {/each}
          </div>
        {/if}
      </div>
      <div class="author">
        <span class="identity"><UserCircle size={16}/>Автор <strong>{share.ownerNickname||share.ownerPeerId.slice(0,8)}</strong></span>
        {#if author?.Count}
          <span class="reputation"><Star size={13} weight="fill" class="text-amber-400"/>{author.Stars.toFixed(2).replace('.',',')}</span>
          <small>{author.Status} · Оценок {author.Count} · Участников {author.People}</small>
        {:else}
          <small>Репутация пока не сформирована</small>
        {/if}
      </div>
    </div>
    {#if score.Traits && Object.keys(score.Traits).length}
      <div class="line">
        {#each Object.entries(score.Traits).sort((a,b)=>b[1]-a[1]) as [tag,count]}
          <button class:negative={negative(tag)} class:positive={!negative(tag)} class:active={trait===tag} onclick={()=>trait=trait===tag?'':tag}>{tagLabel(tag)} · {count}</button>
        {/each}
      </div>
    {/if}
    <div class="line actions">
      {#if !share.isOwner && view.Rights.OK}
        <button class="accent" onclick={()=>begin('vote')}><Star size={15}/>{vote(view?.Me??'')?'Изменить оценку':'Оценить'}</button>
      {/if}
      <button class:accent={share.isOwner || !view.Rights.OK} onclick={()=>begin('review')}><PencilSimple size={15}/>{reviews.some(r=>r.Actor===view?.Me)?'Изменить отзыв':'Написать отзыв'}</button>
      <button class="report" onclick={()=>begin('report')}><Flag size={14}/>Пожаловаться</button>
    </div>
    {#if !share.isOwner && !view.Rights.OK}
      <small>{view.Rights.Complete?'Подтверждено '+view.Rights.Percent.toFixed(1)+'% передачи. Для оценки нужно 80%.':'Для оценки скачайте эту версию полностью. Оставить отзыв можно уже сейчас.'}</small>
    {/if}
    {#if form}
      <div class="editor">
        {#if form==='switch'}
          <p>Проверенные части сохранятся. Голосовать можно только в комнате, подтвердившей хотя бы 80% объёма. При 60/40 останутся доступны только отзывы.</p>
        {:else if form==='vote'}
          <div class="flex">{#each [1,2,3,4,5] as n}<button class="star" class:lit={stars>=n} aria-label={n+' из 5'} aria-pressed={stars===n} onclick={()=>stars=n}><Star size={22} weight={stars>=n?'fill':'regular'}/></button>{/each}</div>
          <div class="line">
            {#each view.Traits as tag,i}
              <button class:active={tags.includes(tag)} class:negative={negative(tag)} class:positive={!negative(tag)}
                onclick={()=>tags=tags.includes(tag)?tags.filter(t=>t!==tag):[...tags.filter(t=>i>=10||t!==view?.Traits[i^1]),tag]}>{tagLabel(tag)}</button>
            {/each}
          </div>
        {:else}
          <strong>{form==='reply'?'Ответ для '+(items.find(i=>i.Actor===mention)?.Name??'участника'):form==='report'?'Закрытая жалоба':'Ваш отзыв'}</strong>
          <textarea aria-label="Текст" bind:value={text} maxlength="2000" rows="3" placeholder={form==='report'?'Опишите нарушение и причину обращения':'Напишите о раздаче'}></textarea>
        {/if}
        <div class="line">
          <button class="accent" disabled={pending||(form==='vote'?!stars:form!=='switch'&&!text.trim())} onclick={submit}>{form==='switch'?'Продолжить':form==='report'?'Отправить жалобу':'Сохранить'}</button>
          <button onclick={()=>form=''}>Отмена</button>
        </div>
      </div>
    {/if}
    {#if score.Count}
      <details><summary>Голоса участников</summary>
        {#each items.filter(i=>i.Kind==='vote'&&!i.Hidden) as v}
          <div class="line">{v.Name} · ★ {v.Stars}
            {#if v.Actor!==view.Me}<button onclick={()=>begin('report',v.Key)}>Сообщить о накрутке</button>{/if}
          </div>
        {/each}
      </details>
    {/if}
    {#if trait}<button onclick={()=>trait=''}>Сбросить фильтр · {tagLabel(trait)} ×</button>{/if}
    {#each reviews.filter(r=>!trait||vote(r.Actor)?.Traits?.includes(trait)).slice(0,rowLimit) as r (r.Key)}
      {@const rating=vote(r.Actor)}
      {@const replies=items.filter(i=>i.Kind==='reply'&&i.Target===r.Key).reverse()}
      <article>
        <div class="line"><strong>{r.Name}</strong>{#if r.Actor===share.ownerPeerId}<small>Автор раздачи</small>{/if}
          {#if rating}<span class="lit">★ {rating.Stars} · Скачивание подтверждено</span>{/if}
          <small>{new Date(r.Time*1000).toLocaleDateString('ru')}{r.Rev>1?' · изменено':''}</small>
        </div>
        <p>{r.Hidden?'Текст скрыт модератором':r.Text}</p>
        <small>{rating?.Traits?.map(tagLabel).join(' · ')??''}</small>
        <div class="line">
          <button onclick={()=>begin('reply',r.Key,r.Actor)}>Ответить</button>
          {#if r.Actor!==view.Me}
            <button onclick={()=>begin('report',r.Key)}>Жалоба на отзыв</button>
            {#if rating}<button onclick={()=>begin('report',rating.Key)}>Сообщить о накрутке</button>{/if}
          {/if}
        </div>
        {#if replies.length}
          <details><summary>Ответы · {replies.length}</summary>
            {#each replies as a}
              <div class="response"><strong>{a.Name}</strong> {a.Actor===share.ownerPeerId?' · Автор раздачи':''}
                <small> → @{items.find(i=>i.Actor===a.Mention)?.Name??'участник'}</small>
                <p>{a.Hidden?'Ответ скрыт':a.Text}</p>
                <button onclick={()=>begin('reply',r.Key,a.Actor)}>Ответить</button>
                {#if a.Actor!==view.Me}<button onclick={()=>begin('report',a.Key)}>Пожаловаться</button>{/if}
              </div>
            {/each}
          </details>
        {/if}
      </article>
    {/each}
    {#if reviews.length>rowLimit}<button onclick={()=>rowLimit+=10}>Ещё отзывы</button>{/if}
  {/if}
  {#if notice}<p role="status">{notice}</p>{/if}
</section>
<style>
  @import './quality.css';
  .quality.share-quality {
    padding: 0;
    background: transparent;
    container-type: inline-size;
    font-variant-numeric: tabular-nums;
  }
  header, .room, .summary, .rating, .empty-stars, .author, .identity, .reputation, .actions button, .star {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  header { justify-content: space-between; gap: 12px; flex-wrap: wrap; }
  h4 { font-size: 11px; font-weight: 500; letter-spacing: .05em; text-transform: uppercase; }
  .room { min-width: 0; max-width: 100%; font-size: 11.5px; gap: 4px; }
  .overview { padding: 14px; border-radius: var(--radius-surface); background: var(--bg-surface); }
  .stats { display: grid; grid-template-columns: minmax(126px, 2fr) 3fr; align-items: center; gap: 20px; }
  .summary { flex-direction: column; align-items: flex-start; gap: 3px; }
  .rating { font-size: 26px; font-weight: 600; color: var(--text-primary); line-height: 1.2; }
  .rating small { font-weight: 400; align-self: flex-end; padding-bottom: 2px; }
  .stats.empty { display: block; }
  .empty .summary { flex-direction: row; align-items: center; flex-wrap: wrap; gap: 8px 12px; }
  .empty-stars { gap: 3px; color: color-mix(in srgb, var(--color-white) 38%, transparent); }
  .empty small, .author small { margin-inline-start: auto; }
  .distribution { display: grid; gap: 2px; }
  .bar { display: grid; grid-template-columns: 1ch 1fr minmax(2ch,auto); align-items: center; gap: 8px; font-size: 11px; text-align: right; }
  .track { height: 5px; background: var(--divider); border-radius: 6px; }
  .track div { height: 100%; background: var(--color-amber-400); border-radius: inherit; }
  .author { border-top: 1px solid var(--divider); margin-top: 12px; padding-top: 11px; flex-wrap: wrap; gap: 6px 12px; }
  .identity { min-width: 0; }
  .identity :global(svg), .room :global(svg) { flex-shrink: 0; }
  .reputation { gap: 4px; color: var(--text-primary); }
  .quality .actions { gap: 8px; }
  .actions button { padding-inline: 12px; justify-content: center; }
  .actions .report { background: transparent; color: var(--text-secondary); margin-inline-start: auto; padding-inline: 8px; }
  .actions .report:enabled:hover { color: var(--color-rose-300); background: color-mix(in srgb, var(--color-rose-300) 10%, transparent); }
  .quality .star { padding: 4px; background: transparent; color: var(--text-secondary); }
  .quality .lit, .quality .star:hover { color: var(--color-amber-400); }
  .quality .negative, .quality .positive { display: inline-flex; gap: 7px; align-items: center; }
  .quality .negative::before, .quality .positive::before {
    content: '';
    width: 6px;
    height: 6px;
    flex-shrink: 0;
    background: var(--color-rose-400);
    border-radius: 50%;
  }
  .quality .positive::before { background: var(--color-emerald-400); }
  .quality .negative.active { border-color: var(--color-rose-400); }
  .quality .positive.active { border-color: var(--color-emerald-400); }
  .response { margin: 8px 0; padding-left: 12px; border-left: 2px solid var(--divider); }
  .source { display: block; width: 100%; margin-top: 5px; }
  @container (max-width: 330px) {
    .stats { grid-template-columns: 1fr; gap: 10px; }
    .summary { flex-direction: row; align-items: center; flex-wrap: wrap; gap: 10px; }
    .actions .report { margin-inline-start: 0; }
  }
</style>
