/*
one-liner to eval this script:

fetch('https://gwenserve.ghost-bowfin.ts.net:8143/drop/tricks.js').then(r => r.text()).then(t => eval(t)); 

the online viewer displays all content in an iframe. the iframe contains several pages at a time, which each are marked
with an element that looks like:

`<span id="page_12" class="right_1" epub:type="pagebreak" title="12"></span>`
*/

(() => {
  const maxSamePages = 20;
  const dropURL = 'https://gwenserve.ghost-bowfin.ts.net:8143/drop/drop';
  const dropKind = "ebook";

  const state = {
    first: true,
    samePagesCount: 0,
  };

  const header = document.querySelector('nav[id=ebooks-nav]').querySelector('h1');
  const author = header.querySelector('span').textContent;
  const title = header.textContent.substring(0, header.textContent.length - (author.length + 1));
  console.log(`from: ${title} BY ${author}`);

  const sendContent = async (data, fname) => {
    fname = typeof fname === "undefined" ? "" : fname;
    const response = await fetch(dropURL, {
      method: 'POST',
      headers: {
        'X-Drop-Kind': dropKind,
        'X-Drop-Title': `${author} - ${title}`,
        'X-Drop-New': state.first || fname !== '',
        'X-Drop-File': fname,
      },
      body: data,
    });
    if (fname === '' && state.first) {
      state.first = false;
      if (response.ok) {
        const blob = await response.json();
        window.open(blob.link, '_blank');
      }
    }
  };

  const nextBtn = Array.from(document.querySelectorAll('button')).filter(
    btn => btn.innerHTML.trim().startsWith('Next')
  )[0];

  const pagesRead = new Set();

  const readPages = async () => {
    const frame = Array.from(document.getElementsByTagName('iframe'))[0];
    const content = frame.contentDocument.body;
    const pageBreaks = Array.from(content.querySelectorAll('[epub\\:type="pagebreak"]'));

    if (pageBreaks.length > 0) {
      const firstPage = pageBreaks[0].id.replace(/^page_/gi, '');
      const lastPage = pageBreaks[pageBreaks.length - 1].id.replace(/^page_/gi, '');
      //console.log(`pages ${firstPage} to ${lastPage}`);
      const key = `${firstPage}-${lastPage}`;
      if (pagesRead.has(key)) {
        return false;
      }
      console.log(`pages ${firstPage} to ${lastPage}`);
      pagesRead.add(key);
    }

    await sendContent(content.innerHTML);

    const images = Array.from(content.querySelectorAll('img'));
    images.forEach(img => setTimeout(async () => {
      const width = img.width;
      const height = img.height;
      const response = await fetch(img.src);
      if (!response.ok) {
        console.log(`couldn't fetch image ${img.src}`);
      }
      let ext = 'dat';
      const headers = response.headers;
      try {
        const contentType = headers.get('Content-Type');
        const parts = contentType.split("/");
        if (parts.length >= 2) {
          ext = parts[1];
        }
      } catch (e) {
        console.log('could not determine image content type.');
      }
      const bytes = await response.bytes();
      console.log(`image ${img.src} had ${bytes.length} bytes and dimensions ${width} x ${height}.`);
      let name = img.src;
      const slash = name.lastIndexOf('/');
      if (slash >= 0) {
        name = name.substring(slash + 1);
      }
      await sendContent(bytes, name);
    }), 1);
    return true;
  };

  const readBook = async () => {
    const newPages = await readPages();
    if (newPages) {
      state.samePagesCount = 0;
    } else {
      state.samePagesCount++;
      if (state.samePagesCount > maxSamePages) {
        console.log('probably at the end of the book.');
      }
    }
    console.log('next page ...');
    nextBtn.click();
    setTimeout(readBook, 1000);
  };

  setTimeout(readBook, 1);
})();

