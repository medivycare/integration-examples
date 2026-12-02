/** Minimal CSV reader (quotes, "" escapes, CRLF). Returns one object per row, keyed by the header. */
export function parseCsv(text: string): Record<string, string>[] {
  const rows: string[][] = []
  let row: string[] = []
  let cell = ""
  let quoted = false
  for (let i = 0; i < text.length; i++) {
    const ch = text[i]!
    if (quoted) {
      if (ch === '"' && text[i + 1] === '"') { cell += '"'; i++ }
      else if (ch === '"') quoted = false
      else cell += ch
    } else if (ch === '"') quoted = true
    else if (ch === ",") { row.push(cell); cell = "" }
    else if (ch === "\n" || ch === "\r") {
      if (ch === "\r" && text[i + 1] === "\n") i++
      row.push(cell); cell = ""
      rows.push(row); row = []
    } else cell += ch
  }
  if (cell !== "" || row.length) { row.push(cell); rows.push(row) }

  const [header, ...body] = rows.filter((r) => r.some((c) => c.trim() !== ""))
  if (!header) return []
  const names = header.map((h) => h.trim())
  return body.map((r) => Object.fromEntries(names.map((name, i) => [name, (r[i] ?? "").trim()])))
}
