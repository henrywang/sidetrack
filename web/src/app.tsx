import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react'
import { api, Unreachable, type Data, type Saved, type Status, type Task } from './api'
import { AgentDialog, ProjectDialog, TaskForm } from './forms'
import { Board } from './board'
import { Manage } from './manage'
import { Now } from './now'
import { TaskPage } from './task'
import { dueText, ended, isAgent, needing } from './words'

export interface Route { page: string; id: number; query: URLSearchParams }
function readRoute(): Route {
  const [path, query] = location.hash.replace(/^#\/?/, '').split('?')
  const [page, id] = path.split('/')
  return { page: page || 'now', id: Number(id) || 0, query: new URLSearchParams(query) }
}
export const go = (to: string) => { location.hash = to }

interface Toast { text: string; error?: boolean; undo?: () => Promise<unknown> }
interface App {
  data: Data
  route: Route
  /** Runs a change, reloads, and shows any problem. Resolves to undefined if it failed. */
  act: <T>(change: () => Promise<T>) => Promise<T | undefined>
  say: (toast: Toast) => void
  setStatus: (t: Task, status: Status) => Promise<unknown>
  moveTask: (t: Task, status: Status, before: number) => Promise<unknown>
  newTask: (preset?: Partial<Task>) => void
  editTask: (t: Task) => void
  older: () => void
}
const Context = createContext<App | null>(null)
export const useApp = () => useContext(Context)!

export function Logo() {
  return <svg width="26" height="26" viewBox="0 0 100 100" fill="none" aria-hidden="true">
    <rect width="100" height="100" rx="22.5" fill="#20495A" />
    <path d="M24 74H50C73 74 73 50 50 50C27 50 27 26 50 26H64" stroke="#6FBDD6" strokeWidth="10" strokeLinecap="round" />
    <circle cx="72" cy="26" r="12.5" fill="#F088B7" />
  </svg>
}

export function RepoIcon() {
  return <svg className="repo" width="14" height="14" viewBox="0 0 14 14" fill="none" role="img" aria-label="git repo">
    <circle cx="3.5" cy="2.8" r="1.6" /><circle cx="3.5" cy="11.2" r="1.6" /><circle cx="10.5" cy="4.6" r="1.6" />
    <path d="M3.5 4.4v5.2M10.5 6.2c0 2.2-3 2.2-6 3.6" />
  </svg>
}

type Open = { what: 'task'; task?: Task; preset?: Partial<Task> } | { what: 'project'; id: number } | { what: 'agent'; id: number } | null

export function Root() {
  const [data, setData] = useState<Data | null>(null)
  const [down, setDown] = useState('')
  const [route, setRoute] = useState(readRoute)
  const [toast, setToast] = useState<Toast | null>(null)
  const [open, setOpen] = useState<Open>(null)
  const finished = useRef(60)
  const rev = useRef(0)
  const latest = useRef(0)

  const load = useCallback(async () => {
    const turn = ++latest.current
    const d = await api<Data>('GET', `state?finished=${finished.current}`)
    if (turn !== latest.current) return // a newer answer is on its way
    rev.current = d.rev
    setData(d)
    setDown('')
  }, [])

  const say = useCallback((t: Toast) => setToast(t), [])
  useEffect(() => {
    if (!toast) return
    const timer = setTimeout(() => setToast(null), toast.error ? 12000 : 7000)
    return () => clearTimeout(timer)
  }, [toast])

  const act = useCallback(async <T,>(change: () => Promise<T>) => {
    try {
      const out = await change()
      await load()
      return out
    } catch (e) {
      setToast({ text: (e as Error).message, error: true })
      load().catch(() => {})
      return undefined
    }
  }, [load])

  // Pick up changes made by the st command or another window, and a new day.
  useEffect(() => {
    let stopped = false
    let today = ''
    const check = async () => {
      if (stopped || document.hidden) return
      try {
        const r = await api<{ rev: number; today: string }>('GET', 'rev')
        if (r.rev !== rev.current || r.today !== today) { today = r.today; await load() }
        setDown('')
      } catch (e) {
        if (!stopped) setDown(e instanceof Unreachable ? e.message : (e as Error).message)
      }
    }
    check()
    const timer = setInterval(check, 2000)
    document.addEventListener('visibilitychange', check)
    return () => { stopped = true; clearInterval(timer); document.removeEventListener('visibilitychange', check) }
  }, [load])

  useEffect(() => {
    const change = () => { setRoute(readRoute()); setOpen(null) }
    addEventListener('hashchange', change)
    return () => removeEventListener('hashchange', change)
  }, [])

  const newTask = useCallback((preset?: Partial<Task>) => setOpen({ what: 'task', preset }), [])
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      const typing = (e.target as HTMLElement).closest('input, textarea, select, dialog')
      if (typing || e.metaKey || e.ctrlKey || e.altKey) return
      if (e.key === 'c') { e.preventDefault(); newTask() }
      const box = document.querySelector<HTMLInputElement>('#quick')
      if (e.key === '/' && box) { e.preventDefault(); box.focus() }
    }
    addEventListener('keydown', key)
    return () => removeEventListener('keydown', key)
  }, [newTask])

  const app = useMemo<App | null>(() => {
    if (!data) return null
    const report = (t: Task, saved: Saved | undefined, status: Status) => {
      const rolled = saved?.rolled
      if (rolled) {
        say({
          text: `Done. The next one is ${dueText(rolled.next, data.today)}.`,
          undo: async () => {
            await api('DELETE', `tasks/${rolled.copy_id}`)
            await api('PATCH', `tasks/${t.id}`, { due: rolled.due, status: rolled.status })
          },
        })
      } else if (saved && status === 'done' && t.status !== 'done') {
        say({ text: `Finished: ${t.title}`, undo: () => api('PATCH', `tasks/${t.id}`, { status: t.status }) })
      }
    }
    return {
      data, route, act, say, newTask,
      setStatus: async (t, status) => report(t, await act(() => api<Saved>('PATCH', `tasks/${t.id}`, { status })), status),
      moveTask: async (t, status, before) => report(t, await act(() => api<Saved>('POST', `tasks/${t.id}/move`, { status, before })), status),
      editTask: t => setOpen({ what: 'task', task: t }),
      older: () => { finished.current += 200; load().catch(() => {}) },
    }
  }, [data, route, act, say, newTask, load])

  if (!app || !data) return <p className="loading">{down || 'Opening Sidetrack…'}</p>

  const project = route.page === 'board' ? route.query.get('project') : null
  const shown = route.page === 'task' ? data.projects.find(p => p.id === data.tasks.find(t => t.id === route.id)?.project_id)?.slug : project
  const needs = needing(data).length + data.sprints.filter(s => ended(s, data.today)).length
  const page = route.page === 'board' ? <Board /> : route.page === 'plan' ? <Manage /> : route.page === 'task' ? <TaskPage key={route.id} id={route.id} /> : <Now />

  return <Context value={app}>
    <div className="shell">
      <nav aria-label="Main">
        <a className="brand" href="#/now"><Logo />Sidetrack</a>
        <a href="#/now" aria-current={route.page === 'now' ? 'page' : undefined}>Now{needs > 0 && <span className="badge" aria-label={`${needs} need you`}>{needs}</span>}</a>
        <a href="#/board" aria-current={(route.page === 'board' && !project) || route.page === 'plan' ? 'page' : undefined}>Board</a>
        <h2>Projects</h2>
        {data.projects.map(p => <a key={p.id} href={`#/board?project=${encodeURIComponent(p.slug)}`} aria-current={shown === p.slug ? 'page' : undefined}><span className="cut">{p.name}</span>{p.repo && <RepoIcon />}</a>)}
        <button className="quiet" onClick={() => setOpen({ what: 'project', id: 0 })}>Add a project</button>
        <h2>Agents</h2>
        {data.agents.map(a => {
          const mine = data.tasks.filter(t => t.assignee === a.name && t.status !== 'done')
          const waiting = mine.some(t => t.needs), busy = mine.some(t => t.status === 'doing')
          return <button key={a.id} className="agent" onClick={() => setOpen({ what: 'agent', id: a.id })}>
            <span className="cut">{a.name}</span>
            <small className={waiting ? 'need' : ''}>{waiting ? 'Waiting for you' : busy ? `Active ${a.seen ? ago2(a.seen) : ''}` : a.seen ? 'Idle' : 'Not used yet'}</small>
          </button>
        })}
        <button className="quiet" onClick={() => setOpen({ what: 'agent', id: 0 })}>Add an agent</button>
        <div className="foot"><button className="quiet" onClick={exportAll(app)}>Export everything</button><small title={`Version ${data.version}`}>{data.computer}</small></div>
      </nav>
      <main>
        {down && <p className="banner" role="alert">{down}</p>}
        {page}
      </main>
    </div>
    {open?.what === 'task' && <TaskForm task={open.task} preset={open.preset} close={() => setOpen(null)} />}
    {open?.what === 'project' && <ProjectDialog project={data.projects.find(p => p.id === open.id)} close={() => setOpen(null)} />}
    {open?.what === 'agent' && <AgentDialog agent={data.agents.find(a => a.id === open.id)} close={() => setOpen(null)} />}
    {toast && <div className={'toast' + (toast.error ? ' bad' : '')} role={toast.error ? 'alert' : 'status'}>
      <span>{toast.text}</span>
      {toast.undo ? <button onClick={() => { const undo = toast.undo!; setToast(null); act(undo) }}>Undo</button> : <button onClick={() => setToast(null)}>Close</button>}
    </div>}
  </Context>
}

function ago2(stamp: string) {
  const min = Math.floor((Date.now() - Date.parse(stamp)) / 60000)
  return min < 1 ? 'now' : min < 60 ? `${min} min ago` : min < 1440 ? `${Math.floor(min / 60)} h ago` : `${Math.floor(min / 1440)} d ago`
}

const exportAll = (app: App) => async () => {
  const all = await app.act(() => api('GET', 'export'))
  if (!all) return
  const url = URL.createObjectURL(new Blob([JSON.stringify(all, null, 2)], { type: 'application/json' }))
  const a = document.createElement('a')
  a.href = url
  a.download = `sidetrack-${app.data.today}.json`
  a.click()
  setTimeout(() => URL.revokeObjectURL(url), 5000)
}

/** The small branch line: hollow dots are agents, filled dots are you, pink needs you. */
export function Track({ task }: { task: Task }) {
  if (!task.track || task.status === 'done' || !(isAgent(task.assignee) || task.needs)) return null
  return <span className="track" aria-hidden="true">
    {[...task.track].map((c, i) => <i key={i} className={c === 'y' ? 'you' : ''} />)}
    {task.needs && <i className="signal" />}
  </span>
}
