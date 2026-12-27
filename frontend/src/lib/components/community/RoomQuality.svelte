<script lang="ts">
  import { communityStore as store } from '../../stores/community.svelte';
  import {qualityAction,type Item,type Snapshot} from '../../utils/quality';
  let {data,room}:{data:Snapshot;room:string}=$props();
  let selected=$state('');
  let reason=$state('');
  let status=$state('');
  let busy=$state(false);
  let cases=$derived(data.Items.filter(i=>['report','appeal','audit'].includes(i.Kind)));
  const find=(kind:string,target:string)=>data.Items.find(i=>i.Kind===kind&&i.Target===target);
  const notices:Record<string,string>={vote:'Оценки',review:'Отзывы',reply:'Ответы',report:'Жалобы',appeal:'Апелляции',taking:'Рассмотрение',result:'Решения',audit:'Меры'};
  const measures:Record<string,string>={hide:'Текст скрыт',exclude:'Голос исключён',restore:'Мера отменена'};
  async function send(kind:string,fields:Record<string,unknown>){
    busy=true;
    try{
      await qualityAction(room,kind,fields);
      store.qualityRevision++;
      status='Сохранено';selected='';reason='';
    }catch(e){status=String(e)}finally{busy=false}
  }
  function decide(i:Item,kind:string,Action=''){
    return send(kind,{Share:i.Share,Hash:i.Hash,Target:kind==='appeal'?i.Target:i.Key,Text:kind==='taking'?'':reason,Action});
  }
</script>

<details>
  <summary>Обращения и журнал · {cases.length} · {store.activeRoom?.title}</summary>
  {#each cases as c (c.Key)}
    {@const s=store.roomShares.find(s=>s.shareId===c.Share)}
    {@const result=find('result',c.Key)}
    {@const audit=c.Kind==='audit'}
    {@const independent=(id:string)=>id!==s?.ownerPeerId&&id!==c.First&&id!==c.Actor&&id!==c.Subject}
    {@const available=[store.activeRoom?.ownerPeerId??'',...(store.activeRoom?.moderators??[])].some(id=>id&&independent(id))}
    <article>
      <strong>{audit?measures[c.Action]:c.Kind==='appeal'?'Апелляция':'Жалоба'} · {s?.title??c.Share} · {c.Hash.slice(0,8)}</strong>
      <small>{new Date(c.Time*1000).toLocaleString('ru')} · {c.Name}</small>
      <p>{c.Text}</p>
      {#if c.Evidence}<p>Предмет обращения · {c.Evidence}</p>{/if}
      {#if !audit}
        {#if result}<p>{result.Action==='accept'?'Удовлетворена':'Отклонена'} · {result.Text}</p>
        {:else}
          <small>{find('taking',c.Key)?'На рассмотрении':!available?'Ожидает независимого модератора':find('ack',c.Key)?'Получена':'Ожидает получения'}</small>
          {#if data.Moderator && independent(data.Me)}
            <div class="line">
              {#if !find('taking',c.Key)}<button disabled={busy} onclick={()=>decide(c,'taking')}>Взять в работу</button>{/if}
              <button onclick={()=>{selected=c.Key;reason=''}}>Рассмотреть</button>
            </div>
          {/if}
        {/if}
      {:else if c.Subject===data.Me && c.Action!=='restore' && !find('appeal',c.Target)}
        <button onclick={()=>{selected=c.Key;reason=''}}>Обжаловать один раз</button>
      {/if}
      {#if selected===c.Key&&!result}
        <textarea bind:value={reason} aria-label="Обоснование" placeholder="Укажите обоснование" maxlength="2000"></textarea>
        <div class="line">
          <button disabled={busy||!reason.trim()} onclick={()=>decide(c,audit?'appeal':'result',audit?'':'accept')}>{audit?'Отправить апелляцию':c.Kind==='appeal'?'Отменить меру':c.Target.includes('vote')?'Подтвердить накрутку и исключить голос':c.Target?'Скрыть текст':'Подтвердить жалобу'}</button>
          {#if !audit}<button disabled={busy||!reason.trim()} onclick={()=>decide(c,'result','reject')}>Отклонить</button>{/if}
          <button onclick={()=>selected=''}>Отмена</button>
        </div>
      {/if}
    </article>
  {:else}<small>Обращений пока нет</small>{/each}
</details>
<details>
  <summary>Репутация авторов и настройки комнаты</summary>
  {#each Object.entries(data.Authors) as [id,a]}
    <div>{store.roomShares.find(s=>s.ownerPeerId===id)?.ownerNickname||id.slice(0,10)} · {a.Count?'★ '+a.Stars.toFixed(2)+' · '+a.Count+' оценок · '+a.People+' участников · ':''}{a.Status}</div>
  {/each}
  <article>
    <strong>Уведомления</strong>
    <div class="line">
      {#each Object.entries(notices) as [kind,label]}
        <label><input type="checkbox" disabled={busy} checked={!data.Muted?.includes(kind)}
          onchange={e=>send('prefs',{Traits:e.currentTarget.checked?data.Muted?.filter(k=>k!==kind):[...(data.Muted??[]),kind]})}/>{label}</label>
      {/each}
    </div>
  </article>
  {#if data.Owner}
    <form class="editor" onsubmit={e=>{
      e.preventDefault();
      const f=new FormData(e.currentTarget);
      void send('policy',{Policy:{Formed:Number(f.get('formed')),Trusted:Number(f.get('trusted')),Minimum:Number(f.get('minimum')),Extra:String(f.get('extra')).split('\n').map(s=>s.trim()).filter(Boolean)}});
    }}>
      <strong>Пороги репутации</strong>
      <div class="line">
        <label>Сформирована от <input type="number" name="formed" value={data.Policy.Formed} min="1" required/> участников</label>
        <label>Проверенный от <input type="number" name="trusted" value={data.Policy.Trusted} min="1" required/> участников</label>
        <label>и <input type="number" name="minimum" value={data.Policy.Minimum} min="1" max="5" step="0.1" required/> ★</label>
      </div>
      <textarea name="extra" aria-label="Дополнительные характеристики" value={data.Policy.Extra?.join('\n')??''} placeholder="Дополнительные характеристики, по одной в строке"></textarea>
      <button disabled={busy}>Сохранить настройки комнаты</button>
    </form>
  {/if}
</details>
{#if status}<small role="status">{status}</small>{/if}
<style>@import './quality.css';</style>
