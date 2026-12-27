import { useEffect, useRef, useState, type KeyboardEvent } from 'react'
import { api, type Quick, type Saved } from './api'
import { useApp } from './app'
import { dueText, REPEAT } from './words'

/** The plain-words box: "Call dentist tomorrow #life". */
export function QuickAdd({ project = 0, sprint = 0 }: { project?: number; sprint?: number }) {
  const { data, act, newTask, say } = useApp()
  const [text, setText] = useState('')
  const [read, setRead] = useState<Quick | null>(null)
  const saving = useRef(false)

  useEffect(() => {
    if (!text.trim()) { setRead(null); return }
    let old = false
    const timer = setTimeout(() => api<Quick>('POST', 'quick', { text }).then(q => { if (!old) setRead(q) }, () => {}), 120)
    return () => { old = true; clearTimeout(timer) }
  }, [text])

  const preset = { project_id: project || undefined, sprint_id: sprint || undefined }
  const save = async (e: KeyboardEvent) => {
    if (e.key !== 'Enter' || e.nativeEvent.isComposing || !text.trim() || saving.current) return
    saving.current = true
    const saved = await act(async () => {
      const q = await api<Quick>('POST', 'quick', { text })
      return api<Saved>('POST', 'tasks', { ...preset, ...q, project_id: q.project_id || preset.project_id })
    })
    saving.current = false
    if (!saved) return
    setText('')
    say({ text: `Added: ${saved.task.title}`, undo: () => api('DELETE', `tasks/${saved.task.id}`) })
  }

  const where = data.projects.find(p => p.id === (read?.project_id || project))?.name ?? data.projects.find(p => p.slug === 'life')?.name ?? data.projects[0]?.name
  const parts = read && [
    `“${read.title}”`, read.due && 'due ' + dueText(read.due, data.today), read.repeat && REPEAT[read.repeat],
    read.priority && `${read.priority} priority`, `in ${where}`, ...read.labels.map(id => data.labels.find(l => l.id === id)?.name),
  ].filter(Boolean).join(', ')

  return <div className="quick">
    <div>
      <input id="quick" aria-label="Add a task" aria-describedby="quick-hint" autoComplete="off" value={text} onChange={e => setText(e.target.value)} onKeyDown={save} placeholder="Add a task, like: Call dentist tomorrow #life" />
      <button className="main" onClick={() => newTask(preset)}>New task</button>
    </div>
    <p id="quick-hint" aria-live="polite">{text.trim() && parts ? `Return adds ${parts}` : ''}</p>
  </div>
}
