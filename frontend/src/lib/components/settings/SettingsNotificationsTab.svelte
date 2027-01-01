<script lang="ts">
  export interface NotificationsConfig {
    enabled: boolean;
    downloadComplete: boolean;
    directMessages: boolean;
    roomMentions: boolean;
    roomAllMessages: boolean;
    sound: boolean;
    onlyWhenInactive: boolean;
  }

  let {
    notifications,
    notifyTestFeedback,
    isTestingNotify,
    onTestNotification,
    onToggleFlag
  }: {
    notifications: NotificationsConfig;
    notifyTestFeedback: string | null;
    isTestingNotify: boolean;
    onTestNotification: () => void;
    onToggleFlag: (key: keyof NotificationsConfig) => void;
  } = $props();

  const mainItems: Array<{ key: keyof NotificationsConfig; label: string; desc: string }> = [
    {
      key: 'downloadComplete',
      label: 'Завершение загрузки',
      desc: 'Уведомление с обложкой игры после успешной загрузки'
    },
    {
      key: 'directMessages',
      label: 'Личные сообщения',
      desc: 'Уведомлять о новых сообщениях в личных чатах сообщества'
    },
    {
      key: 'roomMentions',
      label: 'Упоминания в общем чате',
      desc: 'Отметка @ник, @все или ответ на ваше сообщение'
    },
    {
      key: 'roomAllMessages',
      label: 'Все сообщения в комнатах',
      desc: 'Показывать уведомление на каждое сообщение, даже без упоминания'
    }
  ];

  const extraItems: Array<{ key: keyof NotificationsConfig; label: string; desc: string }> = [
    {
      key: 'sound',
      label: 'Звук уведомлений',
      desc: 'Воспроизводить звуковой сигнал при получении уведомлений'
    },
    {
      key: 'onlyWhenInactive',
      label: 'Только когда окно неактивно',
      desc: 'Не показывать уведомления, пока окно Ducke открыто и в фокусе'
    }
  ];
</script>

<div class="space-y-6">
  <div class="flex items-center justify-between gap-4">
    <h2 class="text-lg font-semibold text-white tracking-tight">Уведомления</h2>
    <div class="flex items-center gap-3">
      {#if notifyTestFeedback}
        <span class="text-[11.5px] text-white/55">{notifyTestFeedback}</span>
      {/if}
      <button
        data-nav-item
        type="button"
        disabled={isTestingNotify}
        onclick={onTestNotification}
        class="h-8 px-3.5 rounded-[6px] bg-white/[0.06] hover:bg-white/[0.11] text-xs font-medium text-white/85 hover:text-white transition-colors duration-150 cursor-pointer disabled:opacity-50"
      >
        {isTestingNotify ? 'Отправка...' : 'Проверить'}
      </button>
    </div>
  </div>

  <div class="rounded-[10px] border border-white/[0.07] bg-white/[0.02] p-5 space-y-5">
    <div class="flex items-center justify-between gap-4 text-xs">
      <div>
        <span class="text-[13.5px] text-white font-medium block">Системные уведомления</span>
        <span class="text-[11.5px] text-white/45">Показывать нативные уведомления Windows и Linux</span>
      </div>
      <button
        data-nav-item
        type="button"
        aria-label="Системные уведомления"
        aria-pressed={notifications.enabled}
        onclick={() => onToggleFlag('enabled')}
        class="w-10 h-5 rounded-full transition-colors duration-150 cursor-pointer relative flex-shrink-0 {notifications.enabled ? 'bg-accent' : 'bg-white/[0.10]'}"
      >
        <span class="w-3.5 h-3.5 rounded-full bg-pure-white transition-all duration-150 absolute top-[3px] {notifications.enabled ? 'left-[22px]' : 'left-[3px]'}"></span>
      </button>
    </div>

    <div class="h-px bg-white/[0.06]"></div>

    <div class="space-y-5 transition-opacity duration-150 {notifications.enabled ? 'opacity-100' : 'opacity-50'}">
      {#each mainItems as item (item.key)}
        <div class="flex items-center justify-between gap-4 text-xs">
          <div>
            <span class="text-[13px] text-white/90 font-medium block">{item.label}</span>
            <span class="text-[11.5px] text-white/45">{item.desc}</span>
          </div>
          <button
            data-nav-item
            type="button"
            aria-label={item.label}
            aria-pressed={notifications[item.key]}
            onclick={() => onToggleFlag(item.key)}
            class="w-10 h-5 rounded-full transition-colors duration-150 cursor-pointer relative flex-shrink-0 {notifications[item.key] ? 'bg-accent' : 'bg-white/[0.10]'}"
          >
            <span class="w-3.5 h-3.5 rounded-full bg-pure-white transition-all duration-150 absolute top-[3px] {notifications[item.key] ? 'left-[22px]' : 'left-[3px]'}"></span>
          </button>
        </div>
      {/each}
    </div>

    <div class="h-px bg-white/[0.06]"></div>

    <div class="space-y-5">
      {#each extraItems as item (item.key)}
        <div class="flex items-center justify-between gap-4 text-xs">
          <div>
            <span class="text-[13px] text-white/90 font-medium block">{item.label}</span>
            <span class="text-[11.5px] text-white/45">{item.desc}</span>
          </div>
          <button
            data-nav-item
            type="button"
            aria-label={item.label}
            aria-pressed={notifications[item.key]}
            onclick={() => onToggleFlag(item.key)}
            class="w-10 h-5 rounded-full transition-colors duration-150 cursor-pointer relative flex-shrink-0 {notifications[item.key] ? 'bg-accent' : 'bg-white/[0.10]'}"
          >
            <span class="w-3.5 h-3.5 rounded-full bg-pure-white transition-all duration-150 absolute top-[3px] {notifications[item.key] ? 'left-[22px]' : 'left-[3px]'}"></span>
          </button>
        </div>
      {/each}
    </div>
  </div>
</div>
