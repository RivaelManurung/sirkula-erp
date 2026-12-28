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

const dateOnlyPattern = /^\d{4}-\d{2}-\d{2}$/;
const timestampPattern = /^(\d{4}-\d{2}-\d{2})[T ](\d{2}:\d{2}(?::\d{2}(?:\.\d+)?)?)(Z|[+-]\d{2}(?::?\d{2})?)?$/;

export function showDate(value: string, time = false): string {
  if (!value) return "—";
  const dateOnly = dateOnlyPattern.test(value);
  const timestamp = timestampPattern.exec(value);
  const offset = timestamp?.[3] ?? "+07:00";
  const normalized = timestamp
    ? `${timestamp[1]}T${timestamp[2]}${offset.length === 3 ? offset + ":00" : offset}`
    : value;
  const date = new Date(normalized);
  if (Number.isNaN(date.valueOf())) return value;
  const [year, month, day] = (dateOnly ? value : today(date)).split("-");
  return `${day}-${month}-${year}${time && !dateOnly ? ` ${clock.format(date)} WIB` : ""}`;
}

export function displayDateValue(value: string): string {
  if (dateOnlyPattern.test(value)) return showDate(value);
  return timestampPattern.test(value) ? showDate(value, true) : value;
}
