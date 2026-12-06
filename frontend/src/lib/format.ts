// Dates et nombres affichés : en français, quelle que soit la langue du
// navigateur

// ago : « il y a 12 s », « il y a 3 min »… puis la date
export function ago(iso: string | undefined, now: Date = new Date()): string {
  if (!iso) return 'jamais'
  const at = new Date(iso)
  if (at.getFullYear() < 2000) return 'jamais' // date zéro de Go
  const s = Math.round((now.getTime() - at.getTime()) / 1000)
  if (s < 5) return "à l'instant"
  if (s < 60) return `il y a ${s} s`
  if (s < 3600) return `il y a ${Math.floor(s / 60)} min`
  if (s < 86400) return `il y a ${Math.floor(s / 3600)} h`
  return 'le ' + at.toLocaleString('fr-FR', { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' })
}

// time : l'heure (13:04:05)
export const time = (iso: string): string => new Date(iso).toLocaleTimeString('fr-FR')

// dateTime : la date et l'heure complètes (infobulles)
export const dateTime = (iso: string): string => new Date(iso).toLocaleString('fr-FR')

// plural : la marque du pluriel d'un mot qui compte n choses
export const plural = (n: number): string => (n > 1 ? 's' : '')
