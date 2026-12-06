// The times the pages show. A time of day is when something happened, by
// the clock on the wall; a duration is how long it took. They keep apart
// names, so the one is never taken for the other.
namespace looprail.format {
  // pad is n in two digits at least: 7 is 07.
  export function pad(n: number): string {
    return (n < 10 ? '0' : '') + n;
  }

  // timeOfDay is the local time at says, as 10:34:07, or 10:34 without its
  // seconds, and '' when at is no time.
  export function timeOfDay(at: string | number | Date, seconds = true): string {
    const d = new Date(at);
    if (Number.isNaN(d.getTime())) return '';
    const hm = pad(d.getHours()) + ':' + pad(d.getMinutes());
    return seconds ? hm + ':' + pad(d.getSeconds()) : hm;
  }

  // stopwatch is a duration of seconds as a running clock counts it: 4:05,
  // and 1:02:05 from an hour on, in whole seconds and never below 0.
  export function stopwatch(seconds: number): string {
    const s = Math.max(0, Math.floor(seconds));
    if (s >= 3600) return Math.floor(s / 3600) + ':' + pad(Math.floor(s / 60) % 60) + ':' + pad(s % 60);
    return Math.floor(s / 60) + ':' + pad(s % 60);
  }

  // duration is a duration of seconds in words: 42s, 3m 5s, 1h 2m, to the
  // nearest second and never below 0.
  export function duration(seconds: number): string {
    const s = Math.max(0, Math.round(seconds));
    if (s < 60) return s + 's';
    const m = Math.floor(s / 60);
    if (m < 60) return m + 'm ' + (s % 60) + 's';
    return Math.floor(m / 60) + 'h ' + (m % 60) + 'm';
  }

  // elapsed is the duration from from to to, or to now without to, in the
  // words of duration, and '' without from.
  export function elapsed(from?: string | number | Date | null, to?: string | number | Date | null): string {
    if (!from) return '';
    const end = to ? new Date(to) : new Date();
    return duration((end.getTime() - new Date(from).getTime()) / 1000);
  }
}
