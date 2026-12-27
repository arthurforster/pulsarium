<script lang="ts">
  import { onMount } from 'svelte'
  import { api, ApiError, type State } from './api'
  import Authorize from './Authorize.svelte'
  import Guest from './Guest.svelte'
  import Home from './Home.svelte'
  import { explain } from './i18n'
  import Login from './Login.svelte'
  import People from './People.svelte'

  const code = location.pathname.match(/^\/connect\/(.+)$/)?.[1]
  const authorize = location.pathname === '/authorize'
  let status = $state<State>()
  let person = '' // the chosen one, empty for the user
  let login = $state(false)
  let error = $state('')

  let timer: ReturnType<typeof setTimeout>

  /** refresh loads the state now and then again and again while someone looks. */
  async function refresh() {
    clearTimeout(timer)
    const asked = person
    try {
      const answer = await api<State>('GET', `state?person=${asked}`)
      if (asked !== person) return // Another person was chosen meanwhile.
      status = answer
      login = false
      error = ''
    } catch (e) {
      if (asked !== person) return
      if (e instanceof ApiError && e.code === 'session') {
        status = undefined
        login = true
        person = ''
      } else if (e instanceof ApiError && e.code === 'unknown') {
        return choose('') // removed on another device
      } else error = explain(e)
    }
    clearTimeout(timer) // Another call can have been faster.
    const soon = status?.syncing || status?.sign_in.state === 'waiting'
    if (!login && !document.hidden) timer = setTimeout(refresh, soon ? 2000 : 20000)
  }

  function choose(id: string): Promise<void> {
    person = id
    return refresh()
  }

  onMount(() => {
    if (code || authorize) return
    const wake = () => {
      if (!login) void refresh()
    }
    void refresh()
    document.addEventListener('visibilitychange', wake)
    return () => {
      clearTimeout(timer)
      document.removeEventListener('visibilitychange', wake)
    }
  })
</script>

<main>
  {#if code}<Guest {code} />
  {:else if authorize}<Authorize />
  {:else if login}<Login onlogin={refresh} />
  {:else if status}
    {#if status.owner}<People {status} {refresh} {choose} />{/if}
    {#key status.person}<Home {status} {refresh} />{/key}
  {/if}
  {#if error}<p class="error" role="alert">{error}</p>{/if}
</main>

<style>
  main {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    align-content: center;
    gap: 1.75rem;
    width: min(100%, 32rem);
    min-height: 100dvh;
    margin: auto;
    padding: 2rem 1.25rem;
  }
</style>
