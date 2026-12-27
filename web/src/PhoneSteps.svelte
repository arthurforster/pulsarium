<!-- Connects a phone. load gets the settings, also to see when it reports. -->
<script lang="ts">
  import { Download, LoaderCircle } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import type { Setup } from './api'
  import type { Brand } from './brands'
  import Copy from './Copy.svelte'
  import Done from './Done.svelte'
  import { explain, t } from './i18n'

  let { brand, load, onclose }: { brand: Brand; load: () => Promise<Setup>; onclose?: () => void } = $props()

  let setup = $state<Setup>()
  let error = $state('')
  let connected = $state(false)
  /** The service reads the cloud of the brand itself. The app only does the login. */
  const direct = $derived(brand.id === 'huawei')
  const onPhone = matchMedia('(pointer: coarse)').matches

  onMount(() => {
    let timer: ReturnType<typeof setTimeout>
    let before: number | undefined
    async function ask() {
      try {
        const now = await load()
        setup = now // The QR code expires.
        before ??= now.last_contact
        error = ''
        connected = now.last_contact > before
      } catch (e) {
        error = explain(e)
      }
      if (!connected) timer = setTimeout(ask, 3000)
    }
    ask()
    return () => clearTimeout(timer)
  })
</script>

{#snippet steps()}
  <ol>
    {#if !direct}
      <li>
        <h3>{t.shareTitle}</h3>
        <p>{brand.app ? t.share(brand.app) : t.shareOther}</p>
      </li>
    {/if}
    <li>
      <h3>{t.appTitle}</h3>
      <p>{direct ? t.appHuawei : t.app}</p>
      <a href="/app.apk" download>{t.appLoad}<Download size={16} aria-hidden="true" /></a>
    </li>
    <li>
      <h3>{t.linkTitle}</h3>
      <p>{direct ? t.linkHuawei : t.link}</p>
      {#if setup}<a class="primary" href={setup.app}>{t.linkOpen}</a>{/if}
    </li>
  </ol>
{/snippet}

{#if connected}
  <Done title={direct ? t.doneAccount(brand.name) : t.donePhone} hint={direct ? t.doneAccountHint : t.donePhoneHint} {onclose} />
{:else}
  {#if onPhone}
    {@render steps()}
  {:else}
    <h3>{t.scanTitle}</h3>
    <p class="soft">{t.scan}</p>
    {#if setup}<img src={setup.qr} alt={t.scanTitle} />{/if}
  {/if}

  <details>
    <summary>{t.otherApp}</summary>
    <div class="stack">
      <p>{t.otherAppHint}</p>
      {#if setup}
        <Copy label={t.address} value={setup.url} />
        <Copy label={t.header} value={setup.header} />
        <Copy label={t.key} value={setup.key} />
      {/if}
    </div>
  </details>

  <p class="waiting" role="status">
    {#if error}<span class="error">{error}</span>{:else}<LoaderCircle size={18} class="spin" aria-hidden="true" />{t.waitingPhone}{/if}
  </p>
{/if}

<style>
  ol {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 1.5rem;
    padding: 0;
    list-style: none;
    counter-reset: step;
  }

  li {
    position: relative;
    padding-left: 2.75rem;
    counter-increment: step;
  }

  li::before {
    content: counter(step);
    position: absolute;
    left: 0;
    top: -0.1rem;
    display: grid;
    place-items: center;
    width: 1.75rem;
    height: 1.75rem;
    border-radius: 50%;
    background: var(--raised);
    font-size: 0.9rem;
    font-weight: 650;
  }

  /* The path to the next step */
  li:not(:last-child)::after {
    content: '';
    position: absolute;
    left: 0.8125rem;
    top: 2.1rem;
    bottom: -1.1rem;
    width: 2px;
    border-radius: 1px;
    background: var(--line);
  }

  li p,
  details p,
  .waiting {
    color: var(--soft);
  }

  li .primary {
    margin-top: 0.75rem;
    text-decoration: none;
  }

  li a:not(.primary) {
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
    margin-top: 0.5rem;
    font-weight: 550;
  }

  img {
    display: block;
    width: 100%;
    max-width: 19rem;
    margin-top: 1rem;
    border-radius: 1rem;
    background: #fff;
    image-rendering: pixelated;
  }

  details {
    margin-top: 1.5rem;
    padding-top: 1rem;
    border-top: 1px solid var(--line);
  }

  summary {
    font-weight: 550;
  }

  details .stack {
    padding-top: 0.75rem;
  }

  .waiting {
    display: flex;
    gap: 0.75rem;
    margin-top: 1.5rem;
    padding: 0.9rem 1rem;
    border-radius: 0.9rem;
    background: var(--raised);
    font-size: 0.95rem;
  }

  .waiting :global(svg) {
    flex: none;
    margin-top: 0.15rem;
    color: var(--pulse);
  }
</style>
