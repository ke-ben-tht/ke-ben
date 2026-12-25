const CHAT_GAP_MS = 30 * 60_000;
const DAY_MS = 24 * 60 * 60_000;

const timeFormatter = new Intl.DateTimeFormat('en-GB', { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });
const weekdayFormatter = new Intl.DateTimeFormat('vi-VN', { weekday: 'short' });
const dayAndMonthFormatter = new Intl.DateTimeFormat('en-GB', { day: '2-digit', month: '2-digit' });
const fullDateFormatter = new Intl.DateTimeFormat('en-GB', { day: '2-digit', month: '2-digit', year: 'numeric' });

function localCalendarDay(date: Date): number {
    return Date.UTC(date.getFullYear(), date.getMonth(), date.getDate());
}

export function startsChatSegment(date: Date, previous?: Date): boolean {
    if (!Number.isFinite(date.getTime())) return false;
    return !previous || !Number.isFinite(previous.getTime()) ||
        date.getTime() - previous.getTime() >= CHAT_GAP_MS ||
        date.getDate() !== previous.getDate() ||
        date.getMonth() !== previous.getMonth() ||
        date.getFullYear() !== previous.getFullYear();
}

export function chatTimestamp(date: Date, now: Date): string {
    const daysOld = (localCalendarDay(now) - localCalendarDay(date)) / DAY_MS;
    const clock = timeFormatter.format(date);
    if (daysOld === 0) return clock;

    const day = weekdayFormatter.format(date);
    if (daysOld > 0 && daysOld < 7) return `${day} ${clock}`;
    const showYear = daysOld >= 365 || date.getFullYear() !== now.getFullYear();
    const dateLabel = showYear ? fullDateFormatter.format(date) : dayAndMonthFormatter.format(date);
    return `${day} ${dateLabel}, ${clock}`;
}
