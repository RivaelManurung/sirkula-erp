"use client"

import { useSyncExternalStore } from "react"
import { initialEntries, type Entry } from "@/lib/catalog"

const key = "sirkula-erp-design-v1"
const change = "sirkula-workspace-change"

type WorkspaceData = { entries: Record<string, Entry[]>; branch: string; company: string; email: string }
const defaults: WorkspaceData = { entries: initialEntries, branch: "Semua cabang", company: "PT Nusantara Distribusi", email: "operasional@example.com" }
let loaded = false
let current = defaults

function snapshot() {
  if (loaded) return current
  loaded = true
  try {
    const stored = localStorage.getItem(key)
    if (stored) current = { ...defaults, ...JSON.parse(stored) }
  } catch {
    current = defaults
  }
  return current
}

function subscribe(listener: () => void) {
  function onStorage(event: StorageEvent) {
    if (event.key !== key && event.key !== null) return
    loaded = false
    listener()
  }
  window.addEventListener(change, listener)
  window.addEventListener("storage", onStorage)
  return () => {
    window.removeEventListener(change, listener)
    window.removeEventListener("storage", onStorage)
  }
}

export function useWorkspace() {
  return useSyncExternalStore(subscribe, snapshot, () => defaults)
}

export function updateWorkspace(update: (previous: WorkspaceData) => WorkspaceData) {
  current = update(snapshot())
  try {
    localStorage.setItem(key, JSON.stringify(current))
  } catch {
    // A blocked storage API still permits changes for the current session.
  }
  window.dispatchEvent(new Event(change))
}

export function saveEntry(path: string, entry: Entry) {
  updateWorkspace((data) => {
    const rows = data.entries[path] ?? []
    const next = rows.some((row) => row.id === entry.id)
      ? rows.map((row) => row.id === entry.id ? entry : row)
      : [entry, ...rows]
    return { ...data, entries: { ...data.entries, [path]: next } }
  })
}

export function visibleAtBranch(entry: Entry, branch: string) {
  return branch === "Semua cabang" || !entry.values.branch || entry.values.branch === branch
}
