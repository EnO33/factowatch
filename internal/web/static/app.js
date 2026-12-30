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

function card(factory) {
  const node = element('article', factory.state, '');
  const add = (tag, className, text) => {
    if (text) node.append(element(tag, className, text));
  };
  add('h2', 'name', factory.name);
  add('p', 'state', factory.state);
  if (factory.pipeline) node.append(pipeline(factory.pipeline, factory.stage));
  add('p', 'step', factory.step);
  if (factory.since) {
    const prefix = factory.state === 'stuck' ? 'no progress for' : 'for';
    add('p', 'duration', `${prefix} ${minutes(factory.since)}`);
  }
  if (factory.retryAt) add('p', 'retry', `retry at ${new Date(factory.retryAt).toLocaleTimeString()}`);
  if (factory.detail !== factory.lastError) add('p', 'detail', factory.detail);
  const age = factory.lastErrorAt ? ` (${minutes(factory.lastErrorAt)} ago)` : '';
  add('p', 'error', factory.lastError && `last error${age}: ${factory.lastError}`);
  return node;
}

async function refresh() {
  const notice = document.getElementById('notice');
  const list = document.getElementById('factories');
  try {
    const response = await fetch('api/factories', { signal: AbortSignal.timeout(30000) });
    if (!response.ok) throw new Error(await response.text());
    const factories = await response.json();
    list.replaceChildren(...factories.map(card));
    list.classList.remove('outdated');
    notice.textContent = factories.length ? '' : 'No factory found.';
  } catch (error) {
    // The cards stay, dimmed: they show the last answer, not the present.
    list.classList.add('outdated');
    notice.textContent = `Cannot read the factories: ${error.message}`;
  }
  // Scheduled after the answer, so that a slow daemon never has two requests.
  setTimeout(refresh, 5000);
}

refresh();
