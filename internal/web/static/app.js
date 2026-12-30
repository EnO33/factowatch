'use strict';

// Everything read from a log is set with textContent: it is never parsed as markup.
function element(tag, className, text) {
  const node = document.createElement(tag);
  node.className = className;
  node.textContent = text;
  return node;
}

function duration(milliseconds) {
  const total = Math.max(0, Math.floor(milliseconds / 60000));
  return total < 60 ? `${total} min` : `${Math.floor(total / 60)} h ${total % 60} min`;
}

function minutes(since) {
  return duration(Date.now() - Date.parse(since));
}

// The text, its #N linked to the pull request or issue N of the repository. The
// host of a link is written here: nothing read can change it. A #N after a word
// or a slash, as in other/repo#5, is left as text.
function linked(node, repo) {
  if (!repo) return node;
  const parts = node.textContent.split(/(?<![\w/&])(#\d+)\b/);
  node.replaceChildren(...parts.map((part, i) => {
    if (i % 2 === 0) return part; // appended as a text node
    const link = document.createElement('a');
    link.href = `https://github.com/${repo}/issues/${part.slice(1)}`; // GitHub redirects to a pull request
    link.textContent = part;
    link.target = '_blank';
    link.rel = 'noreferrer';
    return link;
  }));
  return node;
}

// The steps of the pipeline the factory has logged, the current one highlighted.
// An idle factory runs none: the one it was last at is only marked.
function pipeline(steps, current, idle) {
  const list = element('ol', 'pipeline', '');
  for (const step of steps) {
    const item = element('li', '', step);
    if (step === current && idle) {
      item.className = 'last';
      item.append(element('span', 'unseen', ', last step'));
    } else if (step === current) {
      item.setAttribute('aria-current', 'step');
    }
    list.append(item);
  }
  return list;
}

// The states in the order of the summary, those that may need a human first.
const states = ['stuck', 'failed', 'waiting', 'down', 'paused', 'working', 'checking', 'idle', 'unknown'];

// How many factories are in each state, then the same news for a tab that is not
// in front: the title and the icon name the stuck and failed ones.
function summarise(factories) {
  const count = (state) => factories.filter((factory) => factory.state === state).length;
  const present = states.filter(count);
  document.getElementById('summary').replaceChildren(...present.map((state) => {
    const item = element('li', state, '');
    item.append(element('strong', '', count(state)), ` ${state}`);
    return item;
  }));
  const alerts = present.filter((state) => state === 'stuck' || state === 'failed');
  tab(alerts.map((state) => `${count(state)} ${state}`).join(', '), alerts.length ? 'alert.svg' : 'ok.svg');
}

function tab(news, icon) {
  document.title = news ? `${news} - factowatch` : 'factowatch';
  const link = document.querySelector('link[rel="icon"]');
  if (link.getAttribute('href') !== icon) link.setAttribute('href', icon);
}

// The name of a card in the list: a link that opens its panel. The style
// stretches it over the whole card, so a click anywhere and Enter both work.
function opener(factory) {
  const open = document.createElement('a');
  open.href = `#factory=${encodeURIComponent(factory.container)}`;
  open.textContent = factory.name;
  const title = element('h2', 'name', '');
  title.append(open);
  return title;
}

function card(factory, title) {
  const node = element('article', factory.state, '');
  node.dataset.factory = factory.container;
  const add = (tag, className, text) => {
    if (text) node.append(element(tag, className, text));
  };
  const addLinked = (className, text) => {
    if (text) node.append(linked(element('p', className, text), factory.repo));
  };
  node.append(title);
  add('p', 'state', factory.state);
  if (factory.pipeline) node.append(pipeline(factory.pipeline, factory.stage, factory.state === 'idle'));
  if (factory.step !== factory.stage) addLinked('step', factory.step);
  if (factory.since) {
    const prefix = factory.state === 'stuck' ? 'no progress for' : 'for';
    add('p', 'duration', `${prefix} ${minutes(factory.since)}`);
  }
  if (factory.retryAt) add('p', 'retry', `retry at ${new Date(factory.retryAt).toLocaleTimeString()}`);
  if (factory.detail !== factory.lastError) addLinked('detail', factory.detail);
  const age = factory.lastErrorAt ? ` (${minutes(factory.lastErrorAt)} ago)` : '';
  addLinked('error', factory.lastError && `last error${age}: ${factory.lastError}`);
  return node;
}

// Puts the nodes in place of the children of parent. Unchanged ones stay, and a
// focused link keeps the focus when its card has to be replaced.
function update(parent, nodes) {
  if (nodes.length === parent.children.length && nodes.every((node, i) => node.isEqualNode(parent.children[i]))) return;
  const key = (link) => {
    const { factory, start } = link.closest('[data-factory], [data-start]').dataset;
    return `${factory ?? start} ${link.getAttribute('href')}`;
  };
  const held = parent.querySelector('a:focus');
  const focused = held ? key(held) : '';
  parent.replaceChildren(...nodes);
  if (focused) [...parent.querySelectorAll('a')].find((link) => key(link) === focused)?.focus({ preventScroll: true });
}

// The last answer, and why there is no newer one.
let factories = null;
let problem = '';

const panel = document.getElementById('panel');

// On a desktop the panel sits beside the cards, which stay in use. Narrower, it
// is modal and covers the page.
const wide = matchMedia('(min-width: 60rem)');

function openPanel() {
  if (wide.matches) panel.show();
  else panel.showModal();
}

// The factory named by the fragment of the address: it survives a reload.
function chosen() {
  return new URLSearchParams(location.hash.slice(1)).get('factory');
}

// The log of the panel. At most this many lines stay in the page.
const kept = 2000;
const log = document.getElementById('log');
const resume = document.getElementById('resume');
let stream = null; // the factory followed and its event source

// The list scrolls with the new lines only while the reader is at its end. That
// is remembered: a resize moves the end away without the reader scrolling.
let following = true;
let sized = ''; // the size of the list when it was last settled

function size() {
  return `${log.clientWidth}x${log.clientHeight}`;
}

function atBottom() {
  return log.scrollHeight - log.scrollTop - log.clientHeight < 8;
}

function toBottom() {
  log.scrollTop = log.scrollHeight;
}

// Where the reader is says whether to follow, except at a size not settled yet.
function look() {
  if (size() === sized) following = atBottom();
  resume.hidden = following;
}

// After a resize: back to the end, or still where the reader was.
function settle() {
  sized = size();
  if (following) toBottom();
  look();
}

function followEnd() {
  following = true;
  resume.hidden = true;
  toBottom();
}

function clear() {
  log.replaceChildren();
  followEnd();
}

log.addEventListener('scroll', look);
new ResizeObserver(settle).observe(log);
// A filter changes what there is to scroll: back to the newest lines.
document.querySelector('#logs fieldset').addEventListener('change', followEnd);
resume.addEventListener('click', () => {
  followEnd();
  log.focus(); // the button goes away
});

function append({ at, text, level }) {
  look(); // a scroll of the reader may not have sent its event yet
  const line = element('li', '', '');
  if (level) line.dataset.level = level;
  if (at) line.append(element('time', '', new Date(at).toLocaleTimeString()), ' ');
  line.append(text);
  log.append(line);
  while (log.childElementCount > kept) log.firstElementChild.remove();
  if (following) toBottom();
}

function unfollow() {
  stream?.source.close();
  stream = null;
  clear();
}

// Streams the log of the factory id, unless the panel already does.
function follow(id) {
  if (stream?.id === id) return;
  unfollow();
  const notice = document.getElementById('log-notice');
  notice.textContent = 'Connecting';
  const source = new EventSource(`api/factories/${encodeURIComponent(id)}/logs`);
  stream = { id, source };
  // Each connection starts with the last lines: those of an earlier one would double.
  source.onopen = () => {
    clear();
    notice.textContent = '';
  };
  source.onmessage = (message) => append(JSON.parse(message.data));
  for (const [event, news] of [['end', 'The log is over.'], ['broken', 'The log cannot be read further.']]) {
    source.addEventListener(event, () => {
      source.close();
      notice.textContent = `${news} Open the panel again to follow it.`;
    });
  }
  source.onerror = () => {
    notice.textContent = 'Cannot read the log. Trying again.';
    // The browser retries a lost connection, not a refusal: the next refresh does.
    if (source.readyState === EventSource.CLOSED) stream = null;
  };
}

// The timeline of the panel.
const timeline = document.getElementById('timeline');
const past = document.getElementById('segments');
let asking = null; // the factory whose timeline is on its way

function moment(time) {
  return new Date(time).toLocaleString([], { weekday: 'short', hour: '2-digit', minute: '2-digit' });
}

// A segment takes the colour of the state it is: an agent works, gates check.
const colours = { agent: 'working', gates: 'checking' };

// Draws what a factory did, or nothing. The last segment of a running container
// goes on; any other without an end stopped at a time the log does not say.
function draw(did, repo) {
  const now = Date.now();
  const segments = (did?.segments ?? []).map((segment, i, all) => {
    const last = i === all.length - 1;
    const start = Date.parse(segment.start);
    const end = segment.end ? Date.parse(segment.end) : last && did.running ? now : null;
    const what = segment.kind === 'agent' ? segment.label : [segment.kind, segment.label].filter(Boolean).join(': ');
    const name = [what, segment.target, segment.outcome].filter(Boolean).join(', ');
    let time = end === null ? 'end not logged' : duration(end - start);
    if (end !== null && !segment.end) time += ' so far';
    return { ...segment, start, end, key: segment.start, name, time: `${moment(start)}, ${time}` };
  });

  const from = segments[0]?.start;
  const to = Math.max(...segments.map((segment) => segment.end ?? segment.start));
  // A segment with no end leaves a hole in the bar.
  update(document.getElementById('bar'), segments.filter(({ end }) => to > from && end !== null).map((segment) => {
    const part = element('span', colours[segment.kind] ?? segment.kind, '');
    part.title = `${segment.name} (${segment.time})`;
    part.style.left = `${(100 * (segment.start - from)) / (to - from)}%`;
    part.style.width = `calc(${(100 * (segment.end - segment.start)) / (to - from)}% - 2px)`;
    return part;
  }));
  const ends = to > from ? [moment(from), moment(to)] : [];
  update(document.getElementById('span'), ends.map((text) => element('span', '', text)));

  const totals = did ? [
    ['Working', duration(did.workingSeconds * 1000)],
    ['Waiting for you', duration(did.waitingSeconds * 1000)],
    ['PRs merged', did.merged],
    ['PRs sent back', did.sentBack],
  ] : [];
  update(document.getElementById('totals'), totals.map(([term, value]) => {
    const total = element('div', '', '');
    total.append(element('dt', '', term), element('dd', '', value));
    return total;
  }));

  // The segment at the top of the list stays there when newer ones come above.
  const top = past.scrollTop;
  const seen = top ? [...past.children].find((item) => item.offsetTop + item.offsetHeight > top) : null;
  const offset = seen ? seen.offsetTop - top : 0;
  update(past, segments.reverse().map((segment) => {
    const item = element('li', colours[segment.kind] ?? segment.kind, '');
    item.dataset.start = segment.key;
    item.append(linked(element('strong', '', segment.name), repo), ' ', element('span', '', segment.time));
    return item;
  }));
  const same = seen && [...past.children].find((item) => item.dataset.start === seen.dataset.start);
  if (same) past.scrollTop = same.offsetTop - offset;
}

// Asks for the timeline of the factory, one request at a time, and draws it.
async function showTimeline(factory) {
  const id = factory.container;
  const notice = document.getElementById('timeline-notice');
  if (timeline.dataset.factory !== id) {
    timeline.dataset.factory = id;
    timeline.classList.remove('outdated');
    notice.textContent = 'Reading';
    draw(null);
  }
  if (asking === id) return;
  asking = id;
  try {
    const response = await fetch(`api/factories/${encodeURIComponent(id)}/timeline`, { signal: AbortSignal.timeout(30000) });
    if (!response.ok) throw new Error(await response.text());
    const did = await response.json();
    if (timeline.dataset.factory !== id) return;
    draw(did, factory.repo);
    timeline.classList.remove('outdated');
    notice.textContent = did.segments.length ? '' : 'Nothing logged in the last 24 hours.';
  } catch (error) {
    if (timeline.dataset.factory !== id) return;
    timeline.classList.add('outdated');
    notice.textContent = `Cannot read the timeline: ${error.message}`;
  } finally {
    if (asking === id) asking = null;
  }
}

// The actions on the factory and its container. The token is in the page only
// when factowatch allows them.
const token = document.querySelector('meta[name="factowatch-token"]')?.content;
const actions = document.getElementById('actions');
const buttons = [...actions.querySelectorAll('button')];
const ask = document.getElementById('ask');
const go = document.getElementById('ask-go');
const dangerous = ['restart', 'stop'];
const busy = ['working', 'checking', 'stuck'];
const finishes = 'The factory finishes its current step, then stops taking work.';
const consequences = {
  halt: `Opens a factory:halt issue in {repo}. ${finishes}`,
  resume: `Closes the open factory:halt issues of {repo}: the factory may take work at once.`,
  pause: 'Freezes the container until it is unpaused. An agent under way stops moving, and its network calls may time out.',
  unpause: 'The processes of the container go on from where they were.',
  restart: 'Stops the container, then starts it again.',
  stop: 'Stops the container. The factory does nothing until it is started again.',
  start: 'Starts the container: the factory may take work at once.',
  retry: 'Posts your text on pull request #{pr} of {repo}, then asks for one more review.',
};
const underway = new Set(); // the factories with an action under way
const outcomes = new Map(); // what became of the last action on each factory
let asked = null; // the action awaiting its confirmation
let auditing = false;
const halting = ['halt', 'resume'];
// Whether each factory is halted, as last read for the repository it then named.
// Asked of GitHub, which counts the requests: not at every refresh.
const halts = new Map();
// The pull request each factory waits on, as last read: the same goes for it.
const reviews = new Map();
const retry = document.getElementById('retry');
const retryState = document.getElementById('retry-state');
const decision = document.getElementById('decision');
// The decisions typed and not yet posted, by pull request.
const drafts = new Map();

function draft(key) {
  return drafts.get(key) ?? stored(`draft ${key}`, 'sessionStorage') ?? '';
}

// Also kept by the browser for this tab: a reload does not lose it.
function keep(key, value) {
  drafts.set(key, value);
  remember(`draft ${key}`, value, 'sessionStorage');
}

decision.addEventListener('input', () => {
  decision.setCustomValidity('');
  keep(decision.dataset.key, decision.value);
});

function haltKey(id, repo) {
  return `${id} ${repo}`;
}

for (const button of buttons) {
  button.classList.toggle('danger', dangerous.includes(button.dataset.action));
}

// Shows the buttons that apply to the factory, if actions are allowed.
function showActions(factory) {
  actions.hidden = !token || !factory;
  if (actions.hidden) return;
  const id = factory.container;
  const held = buttons.includes(document.activeElement) ? document.activeElement : null;
  const offered = [...(factory.actions ?? [])];
  const halt = factory.halt ? halts.get(haltKey(id, factory.repo)) : undefined;
  const halted = halt?.answer?.halted;
  if (halted !== undefined) offered.push(halted ? 'resume' : 'halt');
  if (showRetry(factory)) offered.push('retry');
  document.getElementById('halting').hidden = !factory.halt;
  document.getElementById('halt-state').textContent = haltNews(halt);
  for (const button of buttons) {
    button.hidden = !offered.includes(button.dataset.action);
    // Not disabled: that would take the focus away.
    button.setAttribute('aria-disabled', underway.has(id));
  }
  // The focus does not get lost with a button that no longer applies.
  // One of the factory never goes to one of the container: while there is no
  // other, it waits on the sentence that says why.
  if (held?.hidden) {
    const own = document.getElementById('halting');
    const group = factory.halt && own.contains(held) ? own : actions;
    let next = [...group.querySelectorAll('button')].find((button) => !button.hidden);
    // Nor does that of a retry: it waits where its pull request is spoken of.
    if (held.dataset.action === 'retry') next = retry.hidden ? null : retryState;
    (next ?? document.getElementById('halt-state')).focus({ preventScroll: true });
  }
  document.getElementById('action-notice').textContent = outcomes.get(id) ?? '';
  showAudit();
  if (factory.halt) read(halts, haltKey(id, factory.repo), id, 'halt');
  if (factory.retry) read(reviews, reviewKey(id, factory.repo, factory.retry), id, 'retry');
}

function reviewKey(id, repo, pr) {
  return `${id} ${repo}#${pr}`;
}

// Shows the pull request the factory waits on, and says whether it can be
// retried. A field that holds a text stays when the factory waits no more.
function showRetry(factory) {
  const id = factory.container;
  const waiting = Boolean(factory.retry);
  retry.hidden = !waiting && !(decision.dataset.factory === id && decision.value);
  if (retry.hidden) return false;
  if (!waiting) {
    retryState.textContent = 'The factory no longer waits on this pull request. Your text is not sent.';
    return false;
  }
  const { repo, retry: pr } = factory;
  const key = `${repo}#${pr}`;
  decision.dataset.factory = id;
  // Written only for another pull request: a refresh leaves the field alone.
  if (decision.dataset.key !== key) {
    decision.dataset.key = key;
    decision.value = draft(key);
    decision.setCustomValidity('');
  }
  const known = reviews.get(reviewKey(id, repo, pr));
  // The factory may have moved on while it was read: that is not this one.
  const review = known?.answer?.repo === repo && known.answer.pr === pr ? known.answer : undefined;
  const title = [`PR #${pr}`, review?.title].filter(Boolean).join(': ');
  update(document.getElementById('retry-title'), [linked(element('span', '', title), repo)]);
  let news = review ? '' : 'Reading';
  if (review && !review.blocked) news = 'No blocked label: there is nothing to retry.';
  if (known?.error) news = `Cannot read the pull request: ${known.error}`;
  retryState.textContent = news;
  const comments = document.getElementById('comments');
  const newest = comments.lastElementChild;
  update(comments, (review?.comments ?? []).map((comment) => {
    const item = element('li', '', '');
    const at = comment.at ? `, ${moment(comment.at)}` : '';
    item.append(element('strong', '', comment.author), at, element('p', '', comment.body));
    return item;
  }));
  // The newest comment is the one to answer: the list opens at its end.
  if (comments.lastElementChild !== newest) comments.scrollTop = comments.scrollHeight;
  const blocked = review?.blocked === true;
  document.getElementById('answer').hidden = !blocked && !decision.value && document.activeElement !== decision;
  return blocked;
}

function haltNews(halt) {
  if (halt?.error) return `Cannot read whether the factory is paused: ${halt.error}`;
  if (halt?.answer === undefined) return 'Reading';
  return halt.answer.halted ? `Paused: a factory:halt issue is open. ${finishes}` : 'Not paused.';
}

// The sentence of a refusal, with its status.
async function refusal(response) {
  return `${(await response.text()).trim()} (status ${response.status})`;
}

// Asks GitHub, through the route named, about the factory, unless that was read
// in the last 30 s.
async function read(cache, key, id, route) {
  const known = cache.get(key);
  if (known?.asking || Date.now() - known?.at < 30000) return;
  const entry = { ...known, asking: true };
  cache.set(key, entry);
  try {
    const response = await fetch(`api/factories/${encodeURIComponent(id)}/${route}`, { signal: AbortSignal.timeout(30000) });
    if (!response.ok) throw new Error(await refusal(response));
    Object.assign(entry, { answer: await response.json(), error: '' });
  } catch (error) {
    Object.assign(entry, { answer: undefined, error: error.message });
  }
  Object.assign(entry, { asking: false, at: Date.now() });
  // An action run in the meantime knows better, and the panel may show another.
  if (cache.get(key) !== entry || !panel.open || panel.dataset.factory !== id) return;
  const factory = factories.find((one) => one.container === id);
  if (factory) showActions(factory);
}

// The warning follows the state: it may change while the question is open.
function warn() {
  const factory = factories.find((one) => one.container === asked.id);
  const interrupts = dangerous.includes(asked.action) && busy.includes(factory?.state);
  document.getElementById('ask-warning').textContent = interrupts
    ? `The factory is ${factory.state}: the agent is interrupted and may leave uncommitted files.`
    : '';
}

actions.addEventListener('click', (event) => {
  const button = event.target.closest('button');
  if (!button || button.getAttribute('aria-disabled') === 'true') return;
  const id = panel.dataset.factory;
  const factory = factories.find((one) => one.container === id);
  if (!factory) return;
  // What the question names is what is sent with the answer.
  asked = { id, action: button.dataset.action, verb: button.textContent, repo: factory.repo };
  if (asked.action === 'retry') {
    decision.setCustomValidity(decision.value.trim() ? '' : 'Type your decision first.');
    if (!decision.reportValidity()) return;
    Object.assign(asked, { pr: factory.retry, text: decision.value });
  }
  document.getElementById('ask-title').textContent = `${asked.verb} ${factory.name}?`;
  document.getElementById('ask-text').textContent = consequences[asked.action].replace('{repo}', asked.repo).replace('{pr}', asked.pr);
  go.textContent = asked.verb;
  go.classList.toggle('danger', dangerous.includes(asked.action));
  warn();
  ask.returnValue = ''; // Escape would leave the answer of the last time
  ask.showModal();
});

ask.addEventListener('close', () => {
  if (ask.returnValue === 'go') run(asked);
});

async function run({ id, action, verb, repo, pr, text }) {
  if (underway.has(id)) return;
  underway.add(id);
  outcomes.set(id, `${verb}: under way`);
  showPanel();
  try {
    const response = await fetch(`api/factories/${encodeURIComponent(id)}/actions/${action}`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-FactoWatch-Token': token },
      body: JSON.stringify({ repo, pr, text }), // pr and text are of a retry only
      signal: AbortSignal.timeout(150000), // an action has 2 minutes
    });
    if (!response.ok) {
      // A token from before a restart of factowatch is refused.
      const hint = response.status === 403 ? '. Reload the page' : '';
      throw new Error(`${await refusal(response)}${hint}`);
    }
    outcomes.set(id, `${verb}: done`);
    if (halting.includes(action)) halts.set(haltKey(id, repo), { answer: { halted: action === 'halt' }, at: Date.now() });
    // Posted: the field is emptied, unless something else was typed since.
    const key = `${repo}#${pr}`;
    if (action === 'retry' && draft(key) === text) {
      keep(key, '');
      if (decision.dataset.key === key) decision.value = '';
    }
    // A new run has a new log to follow.
    if (stream?.id === id && (action === 'start' || action === 'restart')) unfollow();
  } catch (error) {
    outcomes.set(id, `${verb} failed: ${error.message}`);
    // It may have done part of its work: the state is read again.
    if (halting.includes(action)) halts.set(haltKey(id, repo), { ...halts.get(haltKey(id, repo)), asking: false, at: 0 });
  }
  // Done or not, the pull request may have changed: it is read again.
  if (action === 'retry') reviews.delete(reviewKey(id, repo, pr));
  underway.delete(id);
  soon();
}

async function showAudit() {
  if (auditing) return;
  auditing = true;
  const notice = document.getElementById('audit-notice');
  try {
    const response = await fetch('api/audit', { signal: AbortSignal.timeout(30000) });
    if (!response.ok) throw new Error(await response.text());
    const lines = await response.json();
    update(document.getElementById('audit'), lines.map((line) => element('li', '',
      `${moment(line.at)}, ${line.action} ${line.factory || line.target}${
        line.factory && halting.includes(line.action) ? ` (${line.target})` : ''}: ${line.result}`)));
    notice.textContent = lines.length ? '' : 'No action yet.';
  } catch (error) {
    notice.textContent = `Cannot read the recent actions: ${error.message}`;
  }
  auditing = false;
}

// Opens, fills or closes the panel. A refresh never closes it: a factory that is
// gone is said to be.
function showPanel() {
  const id = chosen();
  if (!id) {
    panel.close();
    return;
  }
  if (!factories) return; // nothing to show before the first answer
  const factory = factories.find((one) => one.container === id);
  const body = document.getElementById('panel-body');
  panel.dataset.factory = id;
  panel.setAttribute('aria-label', factory ? factory.name : id);
  update(body, factory ? [card(factory, element('h2', 'name', factory.name))] : []);
  body.classList.toggle('outdated', problem !== '');
  document.getElementById('panel-notice').textContent = problem || (factory ? '' : `No factory named ${id} is listed.`);
  if (!panel.open) openPanel();
  showActions(factory);
  if (ask.open) warn();
  timeline.hidden = !factory;
  document.getElementById('logs').hidden = !factory;
  if (factory) {
    showTimeline(factory);
    follow(id);
  } else if (stream?.id !== id) unfollow();
}

// Escape and the button close the dialog by themselves: the fragment follows,
// and the focus goes back to the card, even one replaced in the meantime.
panel.addEventListener('close', () => {
  // The event comes late: the panel may have been opened again.
  if (panel.open) return;
  unfollow();
  const id = panel.dataset.factory;
  if (chosen() === id) history.replaceState(null, '', location.pathname + location.search);
  document.querySelector(`#factories [data-factory="${CSS.escape(id)}"] h2 a`)?.focus();
});

addEventListener('hashchange', showPanel);

// A modal dialog closes on Escape by itself, the panel beside the cards does not.
addEventListener('keydown', (event) => {
  if (event.key === 'Escape' && !panel.matches(':modal') && !ask.open) panel.close();
});

// A window that crosses the width opens the panel again, as the other kind.
wide.addEventListener('change', () => {
  if (!panel.open) return;
  ask.close(); // the panel would open over it
  panel.close();
  openPanel();
});

// The choices the browser remembers. One that refuses storage starts without
// them, and the page works all the same.
function stored(key, store = 'localStorage') {
  try {
    return window[store].getItem(key);
  } catch (error) {
    console.warn(`${key} not read`, error);
    return null;
  }
}

function remembered(key) {
  return stored(key) === 'true';
}

function remember(key, value, store = 'localStorage') {
  try {
    window[store].setItem(key, value);
  } catch (error) {
    console.warn(`${key} not saved`, error);
  }
}

const large = document.getElementById('large');
function resize() {
  document.documentElement.classList.toggle('large', large.checked);
}
large.checked = remembered('large');
resize();
large.addEventListener('change', () => {
  resize();
  remember('large', large.checked);
});

// Browser notifications: a factory is told of when it enters one of these states.
const alerting = ['waiting', 'failed', 'stuck'];
const notify = document.getElementById('notify');
let wanted = remembered('notify');
let possible = true; // until the browser refuses to show one
let seen = null; // the last known state of each factory, none before the first answer

function notifying() {
  return possible && wanted && window.Notification?.permission === 'granted';
}

function label() {
  if (!window.Notification) return; // the button stays hidden
  let news = notifying() ? 'on' : 'off';
  if (Notification.permission === 'denied') news = 'blocked by the browser';
  if (!possible) news = 'not possible in this browser';
  notify.textContent = `Notify me: ${news}`;
  notify.hidden = false;
}

notify.addEventListener('click', async () => {
  if (notifying()) {
    wanted = false;
  } else {
    await Notification.requestPermission();
    wanted = Notification.permission === 'granted';
  }
  remember('notify', wanted);
  label();
});

function tell(factory) {
  try {
    // The tag makes one notification of an entry, however many tabs are open.
    const note = new Notification(`${factory.name} is ${factory.state}`, {
      body: factory.detail || factory.step,
      tag: [factory.container, factory.state, factory.since].join(' '),
    });
    note.onclick = () => {
      window.focus();
      location.hash = new URLSearchParams({ factory: factory.container });
      note.close();
    };
  } catch (error) {
    // Most mobile browsers only let a service worker show one.
    console.warn('notification not shown', error);
    possible = false;
  }
}

function announce(factories) {
  const first = seen === null;
  seen ??= new Map();
  for (const factory of factories) {
    const { container, state } = factory;
    const entered = alerting.includes(state) && seen.get(container) !== state;
    if (entered && !first && notifying()) tell(factory);
    if (state !== 'unknown') seen.set(container, state);
  }
  label();
}

label();

let timer = null; // the next refresh, none while one is on its way
let stale = false; // something changed since the one on its way was asked

// Reads the factories now, or again as soon as the answer on its way is in.
function soon() {
  showPanel();
  stale = true;
  if (timer !== null) refresh();
}

async function refresh() {
  clearTimeout(timer);
  timer = null;
  stale = false;
  const notice = document.getElementById('notice');
  const list = document.getElementById('factories');
  const summary = document.getElementById('summary');
  try {
    const response = await fetch('api/factories', { signal: AbortSignal.timeout(30000) });
    if (!response.ok) throw new Error(await response.text());
    factories = await response.json();
    problem = '';
    update(list, factories.map((factory) => card(factory, opener(factory))));
    summarise(factories);
    announce(factories);
    list.classList.remove('outdated');
    summary.classList.remove('outdated');
    notice.textContent = factories.length ? '' : 'No factory found.';
  } catch (error) {
    // The cards stay, dimmed: they show the last answer, not the present.
    list.classList.add('outdated');
    summary.classList.add('outdated');
    // The tab must not go on saying that all is well.
    tab('no answer', 'unknown.svg');
    problem = `Cannot read the factories: ${error.message}`;
    notice.textContent = problem;
  }
  showPanel();
  // Scheduled after the answer, so that a slow daemon never has two requests.
  timer = setTimeout(refresh, stale ? 0 : 5000);
}

refresh();
