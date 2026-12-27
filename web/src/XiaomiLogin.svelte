<!-- Connects a Xiaomi account, in the browser or with a passToken. -->
<script lang="ts">
  import { ArrowUpRight, LoaderCircle } from '@lucide/svelte'
  import { untrack } from 'svelte'
  import type { Api, State } from './api'
  import Done from './Done.svelte'
  import { explain, t } from './i18n'

  interface Props {
    status: State
    api: Api
    /** of an account to connect again */
    region?: string
    refresh: () => Promise<void>
    onclose: () => void
  }
  let { status, api, region: known, refresh, onclose }: Props = $props()

  let region = $state(untrack(() => known ?? status.regions[0]!))
  let userId = $state('')
  let passToken = $state('')
  let page = $state('')
  let busy = $state(false)
  let error = $state('')
  let connected = $state(false)

  // The service reports the end of a login that was started here.
  $effect(() => {
    const login = status.sign_in
    if (!page || login.state === 'waiting') return
    page = ''
    if (login.state === 'failed') error = explain({ code: login.error })
    else connected = true
  })

  async function attempt(action: () => Promise<void>) {
    busy = true
    error = ''
    try {
      await action()
    } catch (e) {
      error = explain(e)
    }
    busy = false
  }

  function signIn() {
    // Browsers only allow a new tab directly after the click.
    const tab = window.open('', '_blank')
    return attempt(async () => {
      try {
        const { url } = await api<{ url: string }>('POST', 'xiaomi/signin', { region })
        await refresh()
        page = url
        if (tab) {
          tab.opener = null
          tab.location.href = url
        }
      } catch (e) {
        tab?.close()
        throw e
      }
    })
  }

  function save(event: SubmitEvent) {
    event.preventDefault()
    return attempt(async () => {
      await api('PUT', 'xiaomi', { user_id: userId, pass_token: passToken, region })
      passToken = ''
      connected = true
      await refresh()
    })
  }
</script>

{#if connected}
  <Done title={t.doneAccount('Xiaomi')} hint={t.doneAccountHint} {onclose} />
{:else}
  <div class="stack">
    <p class="soft">{t.xiaomiHint}</p>
    {#if page}
      <p class="waiting" role="status"><LoaderCircle size={18} class="spin" aria-hidden="true" />{t.waitingXiaomi}</p>
      <a href={page} target="_blank" rel="noreferrer">{t.xiaomiAgain}</a>
    {:else}
      <label>
        <span class="soft">{t.region}</span>
        <select bind:value={region}>
          {#each status.regions as id (id)}<option value={id}>{t.regions[id] ?? id}</option>{/each}
        </select>
      </label>
      <button class="primary" onclick={signIn} disabled={busy}>
        {t.xiaomiLogin}<ArrowUpRight size={18} aria-hidden="true" />
      </button>
    {/if}
    {#if error}<p class="error" role="alert">{error}</p>{/if}
    <details>
      <summary>{t.manual}</summary>
      <form class="stack" onsubmit={save}>
        <label><span class="soft">{t.userId}</span><input bind:value={userId} inputmode="numeric" autocomplete="off" required /></label>
        <label><span class="soft">passToken</span><input bind:value={passToken} type="password" autocomplete="off" required /></label>
        <button class="primary" disabled={busy}>{t.save}</button>
      </form>
    </details>
  </div>
{/if}

<style>
  label span {
    display: block;
    margin-bottom: 0.3rem;
    font-size: 0.9rem;
  }

  .waiting {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    padding: 0.9rem 1rem;
    border-radius: 0.9rem;
    background: var(--raised);
  }

  .waiting :global(svg) {
    color: var(--pulse);
  }

  details {
    margin-top: 0.5rem;
    padding-top: 1rem;
    border-top: 1px solid var(--line);
  }

  summary {
    font-weight: 550;
  }

  form {
    padding-top: 1rem;
  }
</style>
