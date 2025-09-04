const isSome = x => x !== null && typeof(x) !== 'undefined';
const isNone = x => !isSome(x);
const isBlank = x => isNone(x) || `${x}` === '';
const isNotBlank = x => !isBlank(x);

function reportDownload(dl) {
  console.log('reporting', dl);
  document.getElementById('result').innerHTML = `
    <div class="download">
      <div class="field result success ${isBlank(dl.archive_url) ? ' hidden' : ''}">
        <label>Archive URL</label>
        <span>
          <a href="${dl.archive_url}" target="blank_">
          ${decodeURIComponent(dl.archive_url)}
          </a>
        </span>
      </div>
      <div class="field result error${isBlank(dl.err) ? ' hidden' : ''}">
        <label>Error</label>
        <span>${dl.err}</span>
      </div>
      <div class="field">
        <label>Source URL</label>
        <span>${dl.source_url}</span>
      </div>
      <div class="field">
        <label>Download started at</label>
        <span>${dl.started_at}</span>
      </div>
      <div class="field${isBlank(dl.finished_at) ? ' hidden' : ''}">
        <label>Download finished at</label>
        <span>${dl.finished_at}</span>
      </div>
    </div>
  `;
}

async function uploadCookies() {
  const url = document.querySelector('[data-drop="url"]').value;
  const e = document.getElementById('cookies');
  if (isNone(e.files) || e.files.length === 0) {
    return;
  }
  const form = new FormData();
  form.append('url', url);
  for (const f of e.files) {
    form.append(e.getAttribute('name'), f);
  }
  const response = await fetch('cookies', {
    method: 'POST',
    body: form,
  });
  if (!response.ok) {
    console.log(await response.text());
    return;
  }
  console.log(await response.text());
}

const state = {
  download: null,
  interval: null,
  strikes: 0,
};

state.refresh = (async function refresh() {
  const dl = this.download;
  if (isNone(dl)) {
    console.log('no active download');
    return;
  }

  const r = await fetch(`status/${dl.uuid}`);
  if (!r.ok) {
    state.strikes++;
    console.log(`strike ${state.strikes} on ${dl.uuid}`);
    if (state.strikes >= 10) {
      return;
    }
    setTimeout(() => this.refresh(), 500);
    return;
  }
  const blob = await r.json();
  this.download = blob.download;
  reportDownload(blob.download);

  if (isBlank(blob.download.finished_at)) {
    console.log('not finished yet', blob.download);
    setTimeout(() => this.refresh(), 500);
  }
}).bind(state);

async function archive() {
  const url = document.querySelector('[data-drop="url"]').value;
  await uploadCookies();
  const response = await fetch('archive', {
    method: 'POST',
    body: JSON.stringify({
      url,
    }),
  });
  if (response.ok) {
    const r = await response.json();
    state.download = r.download;
    state.strikes = 0;
    state.refresh();
  } else {
    const msg = await response.text();
    reportDownload({
      source_url: url,
      err: msg,
    });
  }
}

function setup() {
  const url = document.querySelector('[data-drop="url"]');
  if (isNone(url)) {
    setTimeout(setup, 100);
  }
  url.addEventListener('click', () => {
    url.focus();
    url.select();
  });
  url.click();
}

setup();
