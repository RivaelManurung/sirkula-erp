const jakarta = "Asia/Jakarta";

export function today(now = new Date(), timeZone = jakarta): string {
  const parts = new Intl.DateTimeFormat("en-CA", {
    timeZone, year: "numeric", month: "2-digit", day: "2-digit",
  }).formatToParts(now);
  const part = (type: Intl.DateTimeFormatPartTypes) => parts.find((entry) => entry.type === type)?.value;
  return `${part("year")}-${part("month")}-${part("day")}`;
}

export function currentMonthStart(now = new Date()): string {
  return `${today(now).slice(0, 7)}-01`;
}


const clock = new Intl.DateTimeFormat("id-ID", { hour: "2-digit", minute: "2-digit", hourCycle: "h23", timeZone: jakarta });

export function showDate(value: string, time = false): string {
  if (!value) return "—";
  const date = new Date(value);
  if (Number.isNaN(date.valueOf())) return value;
  const dateOnly = /^\d{4}-\d{2}-\d{2}$/.test(value);
  const [year, month, day] = (dateOnly ? value : today(date)).split("-");
  return `${day}-${month}-${year}${time && !dateOnly ? ` ${clock.format(date)} WIB` : ""}`;
}

export function displayDateValue(value: string): string {
  return /^\d{4}-\d{2}-\d{2}(?:T\d{2}:\d{2}.*)?$/.test(value) ? showDate(value, value.includes("T")) : value;
}
