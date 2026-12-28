// Calendar dates are YYYY-MM-DD strings. Nothing here uses a Date for one.

export const MONTHS = [
  "January", "February", "March", "April", "May", "June", "July", "August", "September", "October",
  "November", "December",
];

function parts(date: string): [number, number, number] {
  return [Number(date.slice(0, 4)), Number(date.slice(5, 7)), Number(date.slice(8, 10))];
}

/** Days since 1970-01-01. */
export function dayNumber(date: string): number {
  let [year, month] = parts(date);
  const day = parts(date)[2];
  if (month < 3) {
    year -= 1;
    month += 9;
  } else {
    month -= 3;
  }
  const era = Math.floor(year / 400);
  const yearOfEra = year - era * 400;
  const dayOfYear = Math.floor((153 * month + 2) / 5) + day - 1;
  return era * 146097 + yearOfEra * 365 + Math.floor(yearOfEra / 4) - Math.floor(yearOfEra / 100) + dayOfYear - 719468;
}

export function monthOf(date: string): string {
  return date.slice(0, 7);
}

/** The month some months after another one, both as YYYY-MM. */
export function addMonths(month: string, count: number): string {
  const index = Number(month.slice(0, 4)) * 12 + Number(month.slice(5, 7)) - 1 + count;
  return `${String(Math.floor(index / 12)).padStart(4, "0")}-${String((index % 12) + 1).padStart(2, "0")}`;
}

/** "14 December", with the year when it isn't this one. */
export function longDate(date: string, today: string): string {
  const [year, month, day] = parts(date);
  const text = `${day} ${MONTHS[month - 1]}`;
  return year === parts(today)[0] ? text : `${text} ${year}`;
}

/** "14 December", or "14 December 2027" when that day is a year away or more. */
export function nearDate(date: string, today: string): string {
  const [year, month, day] = parts(date);
  const text = `${day} ${MONTHS[month - 1]}`;
  return Math.abs(dayNumber(date) - dayNumber(today)) < 330 ? text : `${text} ${year}`;
}

export function fullDate(date: string): string {
  const [year, month, day] = parts(date);
  return `${day} ${MONTHS[month - 1]} ${year}`;
}

/** "13 Feb" */
export function shortDate(date: string): string {
  const [, month, day] = parts(date);
  return `${day} ${MONTHS[month - 1].slice(0, 3)}`;
}

export function monthName(month: string): string {
  return `${MONTHS[Number(month.slice(5, 7)) - 1]} ${month.slice(0, 4)}`;
}

/** "in 11 months", "in 5 days", "tomorrow" */
export function distance(date: string, today: string): string {
  const days = dayNumber(date) - dayNumber(today);
  if (days === 0) return "today";
  if (days === 1) return "tomorrow";
  const [year, month, day] = parts(date);
  const [thisYear, thisMonth, thisDay] = parts(today);
  const months = (year - thisYear) * 12 + month - thisMonth - (day < thisDay ? 1 : 0);
  if (months < 1) return `in ${days} days`;
  return months === 1 ? "in 1 month" : `in ${months} months`;
}

/** Whether a day is the last one of its month. */
export function isLastOfMonth(date: string): boolean {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(date)) return false;
  return dayNumber(`${addMonths(monthOf(date), 1)}-01`) - dayNumber(date) === 1;
}

function inZone(instant: Date, zone: string): { date: string; time: string } {
  const format = new Intl.DateTimeFormat("en-GB", {
    timeZone: zone, year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hourCycle: "h23",
  });
  const found = Object.fromEntries(format.formatToParts(instant).map(part => [part.type, part.value]));
  return { date: `${found.year}-${found.month}-${found.day}`, time: `${found.hour}:${found.minute}` };
}

/** The current day in the owner's time zone, for a stored copy whose own day may be long ago. */
export function currentDay(zone: string): string {
  return inZone(new Date(), zone).date;
}

/** An instant as "today 09:02" or "20 December 21:14" in the owner's time zone. */
export function timeText(instant: string, zone: string, today: string): string {
  const { date, time } = inZone(new Date(instant), zone);
  if (date === today) return `today ${time}`;
  if (dayNumber(today) - dayNumber(date) === 1) return `yesterday ${time}`;
  return `${longDate(date, today)} ${time}`;
}
