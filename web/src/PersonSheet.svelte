<!-- Adds a person, or changes and removes one, and gives them a password. -->
<script lang="ts">
  import { Trash2 } from '@lucide/svelte'
  import { onMount, untrack } from 'svelte'
  import { api, ownerId, type Person } from './api'
  import Copy from './Copy.svelte'
  import { explain, t } from './i18n'
  import Sheet from './Sheet.svelte'

  interface Props {
    /** nobody means a new one */
    person?: Person
    refresh: () => Promise<void>
    choose: (id: string) => Promise<void>
    onclose: () => void
  }
  let { person, refresh, choose, onclose }: Props = $props()

  // The page behind changes to the new person, but the sheet stays.
  let current = $state(untrack(() => person))
  let name = $state(untrack(() => person?.name ?? ''))
  let password = $state('')
  let token = $state('')
  let error = $state('')
  let busy = $state(false)
  let sure = $state(false)

  const member = $derived(current && current.id !== ownerId ? current : undefined)

  // The token of the owner is in the configuration and not known here.
  onMount(() => {
    if (person && member) void attempt(async () => {
      token = (await api<{ token: string }>('GET', `access?person=${person.id}`)).token
    })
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

  function save(event: SubmitEvent) {
    event.preventDefault()
    return attempt(async () => {
      if (current) {
        await api('PUT', `people/${current.id}`, { name })
        await refresh()
        onclose()
        return
      }
      current = await api<Person>('POST', 'people', { name })
      await newPassword()
      await refresh()
    })
  }

  async function newPassword() {
    password = (await api<{ password: string }>('POST', `people/${current!.id}/password`)).password
  }

  function remove() {
    if (!sure) {
      sure = true
      setTimeout(() => (sure = false), 4000)
      return
    }
    return attempt(async () => {
      await api('DELETE', `people/${current!.id}`)
      onclose()
      await choose('')
    })
  }

  function close() {
    onclose()
    if (!person && current) void choose(current.id)
  }
</script>

<Sheet title={person ? t.editPerson : current ? current.name : t.addPerson} onclose={close}>
  <div class="stack">
    {#if person || !current}
      <form class="stack" onsubmit={save}>
        <label>
          <span class="soft">{t.username}</span>
          <input bind:value={name} maxlength="40" autocomplete="off" required />
        </label>
        <button class="primary" disabled={busy}>{person ? t.saveName : t.addPerson}</button>
      </form>
    {/if}
    {#if member}
      {#if password}
        <p class="soft">{t.startPasswordHint(member.name)}</p>
        <Copy label={t.address} value={location.origin} />
        <Copy label={t.username} value={member.name} />
        <Copy label={t.startPassword} value={password} />
      {:else}<button class="secondary" onclick={() => attempt(newPassword)} disabled={busy}>{t.newStartPassword}</button>{/if}
      {#if token}<Copy label={t.token} value={token} secret />{/if}
      {#if person}
        <button class="remove error" onclick={remove} disabled={busy}><Trash2 size={17} aria-hidden="true" />{sure ? t.removeSure : t.remove}</button>
      {:else}
        <button class="primary" onclick={close}>{t.done}</button>
      {/if}
    {/if}
    {#if error}<p class="error" role="alert">{error}</p>{/if}
  </div>
</Sheet>

<style>
  .secondary {
    min-height: 3rem;
    border-radius: 0.9rem;
    background: var(--raised);
    font-weight: 550;
  }

  .remove {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 0.5rem;
    min-height: 2.75rem;
  }
</style>
