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

  const months = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

  // dayTime is the local day and time at says, as 2 Jan 10:34:07, and ''
  // when at is no time.
  export function dayTime(at: string | number | Date): string {
    const d = new Date(at);
    if (Number.isNaN(d.getTime())) return '';
    return d.getDate() + ' ' + months[d.getMonth()] + ' ' + timeOfDay(d);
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

  // left is a time left of ms in whole minutes up to two hours, rounded
  // up, and in hours to the half hour beyond, as a status update's
  // estimate says it.
  function left(ms: number): string {
    if (ms < 2 * 3600e3) return Math.ceil(ms / 60e3) + ' min';
    return Math.round(ms / 1800e3) / 2 + ' h';
  }

  // etaEnded is what every front says in place of an estimate once the run
  // ended, as model.EstimateEnded is in Go.
  export const etaEnded = 'finished';

  // etaLive says the estimate of an operator's status update still says
  // when the work ends at now, as model.LiveETA does in Go: false with no
  // estimate, once the run ended, as ended says, and once its latest time
  // passed, so every front treats an estimate that ran out as none.
  export function etaLive(eta: { from: string; to: string } | null | undefined, ended: boolean, now?: number | Date): boolean {
    if (!eta || ended) return false;
    const at = now === undefined ? Date.now() : new Date(now).getTime();
    const to = new Date(eta.to).getTime();
    return !Number.isNaN(to) && at < to;
  }

  // etaWords says the estimate of an operator's status update in words,
  // relative to now, as model.ETAWords does in Go, so every front says it
  // the same way: "about 12 to 20 min more", "about 2 to 3.5 h more", "up
  // to 20 min more" once its earliest time passed, etaEnded once the run
  // ended, as ended says, and "unknown" with no estimate or once its latest
  // time passed, as etaLive says.
  export function etaWords(eta: { from: string; to: string } | null | undefined, ended: boolean, now?: number | Date): string {
    if (ended) return etaEnded;
    if (!eta || !etaLive(eta, false, now)) return 'unknown';
    const at = now === undefined ? Date.now() : new Date(now).getTime();
    const from = new Date(eta.from).getTime() - at;
    const to = new Date(eta.to).getTime() - at;
    if (Number.isNaN(from) || Number.isNaN(to)) return 'unknown';
    if (from < 60e3) return 'up to ' + left(to) + ' more';
    let lo = left(from);
    const hi = left(to);
    if (lo === hi) return 'about ' + hi + ' more';
    // One unit is said once: 12 to 20 min, not 12 min to 20 min.
    const [n, unit] = lo.split(' ');
    if (hi.endsWith(' ' + unit)) lo = n;
    return 'about ' + lo + ' to ' + hi + ' more';
  }

  // etaSource says who made the estimate of an operator's status update,
  // as model.ETASource does in Go: "operator's own", "computed" for
  // looprail's, or nothing for an update that does not say.
  export function etaSource(eta: { source?: string } | null | undefined): string {
    switch (eta && eta.source) {
      case 'operator':
        return "operator's own";
      case 'computed':
        return 'computed';
    }
    return '';
  }
}
