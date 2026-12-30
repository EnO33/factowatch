'use strict';

// Everything read from a log is set with textContent: it is never parsed as markup.
function element(tag, className, text) {
  const node = document.createElement(tag);
  node.className = className;
  node.textContent = text;
  return node;
}

function minutes(since) {
  const total = Math.max(0, Math.floor((Date.now() - Date.parse(since)) / 60000));
  return total < 60 ? `${total} min` : `${Math.floor(total / 60)} h ${total % 60} min`;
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

// The steps of the pipeline the factory has logged, the current one marked.
function pipeline(steps, current) {
  const list = element('ol', 'pipeline', '');
  for (const step of steps) {
    const item = element('li', '', step);
    if (step === current) item.setAttribute('aria-current', 'step');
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

function card(factory) {
  const node = element('article', factory.state, '');
  const add = (tag, className, text) => {
    if (text) node.append(element(tag, className, text));
  };
  const addLinked = (className, text) => {
    if (text) node.append(linked(element('p', className, text), factory.repo));
  };
  add('h2', 'name', factory.name);
  add('p', 'state', factory.state);
  if (factory.pipeline) node.append(pipeline(factory.pipeline, factory.stage));
  addLinked('step', factory.step);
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

async function refresh() {
  const notice = document.getElementById('notice');
  const list = document.getElementById('factories');
  const summary = document.getElementById('summary');
  try {
    const response = await fetch('api/factories', { signal: AbortSignal.timeout(30000) });
    if (!response.ok) throw new Error(await response.text());
    const factories = await response.json();
    // Unchanged cards stay: replacing them would take the focus from a link.
    const cards = factories.map(card);
    if (cards.length !== list.children.length || cards.some((node, i) => !node.isEqualNode(list.children[i]))) {
      list.replaceChildren(...cards);
    }
    summarise(factories);
    list.classList.remove('outdated');
    summary.classList.remove('outdated');
    notice.textContent = factories.length ? '' : 'No factory found.';
  } catch (error) {
    // The cards stay, dimmed: they show the last answer, not the present.
    list.classList.add('outdated');
    summary.classList.add('outdated');
    // The tab must not go on saying that all is well.
    tab('no answer', 'unknown.svg');
    notice.textContent = `Cannot read the factories: ${error.message}`;
  }
  // Scheduled after the answer, so that a slow daemon never has two requests.
  setTimeout(refresh, 5000);
}

refresh();
