import { describe, expect, it } from 'vitest';
import { chatTimestamp, startsChatSegment } from './messageTime';

describe('friend chat timestamps', () => {
    it('starts a segment at the first message, after 30 minutes, and on a new calendar day', () => {
        const first = new Date(2026, 6, 1, 10, 1);
        expect(startsChatSegment(first)).toBe(true);
        expect(startsChatSegment(new Date(2026, 6, 1, 10, 30), first)).toBe(false);
        expect(startsChatSegment(new Date(2026, 6, 1, 10, 31), first)).toBe(true);
        expect(startsChatSegment(new Date(2026, 6, 2, 0, 1), new Date(2026, 6, 1, 23, 56))).toBe(true);
        expect(startsChatSegment(new Date('invalid'), first)).toBe(false);
    });

    it('adds Vietnamese weekday, day and month, and year as messages get older', () => {
        const now = new Date(2026, 6, 2, 8);
        const weekdayVi = new Intl.DateTimeFormat('vi-VN', { weekday: 'short' });
        const wed = new Date(2026, 6, 1, 22, 56);
        const mon = new Date(2026, 5, 1, 22, 56);
        const sun = new Date(2025, 5, 1, 22, 56);
        expect(chatTimestamp(new Date(2026, 6, 2, 10, 1), now)).toBe('10:01');
        expect(chatTimestamp(wed, now)).toBe(`${weekdayVi.format(wed)} 22:56`);
        expect(chatTimestamp(mon, now)).toBe(`${weekdayVi.format(mon)} 01/06, 22:56`);
        expect(chatTimestamp(sun, now)).toBe(`${weekdayVi.format(sun)} 01/06/2025, 22:56`);
        expect(chatTimestamp(wed, now)).not.toContain('Wed');
        expect(chatTimestamp(sun, now)).not.toContain('Sun');
    });
});
