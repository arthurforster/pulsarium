<!-- The page on which an app like Claude asks for access. -->
<script lang="ts">
  import { ShieldCheck } from '@lucide/svelte'
  import { onMount } from 'svelte'
  import { api, type AccessRequest } from './api'
  import { explain, t } from './i18n'
  import Login from './Login.svelte'

  const path = `authorize${location.search}`
  let request = $state<AccessRequest>()
  let error = $state('')
  let busy = $state(false)

  async function load() {
    error = ''
    try {
      request = await api<AccessRequest>('GET', path)
    } catch (e) {
      error = explain(e)
    }
  }

  async function decide(allow: boolean) {
    busy = true
    error = ''
    try {
      location.assign((await api<{ url: string }>('POST', path, { allow })).url)
    } catch (e) {
      error = explain(e)
      busy = false
    }
  }

  onMount(load)
</script>

{#if request && !request.signed_in}
  <Login onlogin={load} />
{:else if request}
  <span class="icon"><ShieldCheck size={40} strokeWidth={1.5} /></span>
  <header>
    <h1>{t.allowTitle}</h1>
    <p class="app">{request.local ? t.localApp : request.app}</p>
    <p class="soft">{t.allowHint(request.everyone ? t.everyone : request.name ? t.dataOf(request.name) : t.ownData)}</p>
  </header>
  <div class="stack">
    <button class="primary" onclick={() => decide(true)} disabled={busy}>{t.allow}</button>
    <button class="deny" onclick={() => decide(false)} disabled={busy}>{t.deny}</button>
  </div>
{/if}
{#if error}<p class="error" role="alert">{error}</p>{/if}

<style>
  .icon {
    color: var(--pulse);
  }

  header {
    display: grid;
    gap: 0.75rem;
  }

  .app {
    padding: 0.9rem 1rem;
    border-radius: 1rem;
    background: var(--card);
    font-weight: 600;
    overflow-wrap: anywhere;
  }

  .deny {
    min-height: 2.75rem;
  }
</style>
