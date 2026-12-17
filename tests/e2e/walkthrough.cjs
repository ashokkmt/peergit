const assert = require('node:assert/strict');
const { createHash, createHmac, randomBytes } = require('node:crypto');
const { createServer } = require('node:http');
const { chromium } = require('playwright');

const fixtureStaffPassword = 'synthetic browser faculty passphrase';

function authenticatorCode(secret) {
  const alphabet = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567';
  let bits = '';
  for (const character of secret) bits += alphabet.indexOf(character).toString(2).padStart(5, '0');
  const key = Buffer.from(bits.match(/.{8}/g).map(byte => parseInt(byte, 2)));
  const counter = Buffer.alloc(8);
  counter.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30_000)));
  const digest = createHmac('sha1', key).update(counter).digest();
  const offset = digest.at(-1) & 15;
  return String((digest.readUInt32BE(offset) & 0x7fffffff) % 1_000_000).padStart(6, '0');
}

async function verifyNewAuthenticator(page) {
  await page.getByRole('button', { name: 'Set up authenticator' }).click();
  const secret = page.locator('code').first();
  await page.getByLabel('Authenticator code').fill(authenticatorCode(await secret.innerText()));
  await page.getByRole('button', { name: 'Confirm authenticator' }).click();
  await page.getByText('Save these recovery codes now.', { exact: false }).waitFor();
}

async function staffLoginCode(email) {
  for (let attempt = 0; attempt < 30; attempt++) {
    const mail = await fetch('http://127.0.0.1:8025/view/latest.txt?query=' + encodeURIComponent('to:' + email));
    if (mail.ok) {
      const code = /administrator sign-in code is (\d{6})/.exec(await mail.text())?.[1];
      if (code) return code;
    }
    await new Promise(resolve => setTimeout(resolve, 500));
  }
  throw new Error('Mailpit did not receive an administrator sign-in code');
}

async function staffSetupURL(email) {
  const deadline = Date.now() + 20_000;
  while (Date.now() < deadline) {
    const mail = await fetch('http://127.0.0.1:8025/view/latest.txt?query=' + encodeURIComponent('to:' + email));
    if (mail.ok) {
      const link = /https?:\/\/[^\s<>]+\/(?:admin|faculty)\/password#[A-Za-z0-9_-]{43}/.exec(await mail.text())?.[0];
      if (link) return link;
    }
    await new Promise(resolve => setTimeout(resolve, 500));
  }
  throw new Error('Mailpit did not receive a faculty setup link');
}

async function setupCollegeAdmin(browser, baseURL) {
  const admin = await browser.newPage({ viewport: { width: 390, height: 844 } });
  await admin.goto(await staffSetupURL('college-admin@fixtures.test'));
  await admin.getByLabel('New password').fill(fixtureStaffPassword);
  await admin.getByLabel('Confirm password').fill(fixtureStaffPassword);
  await admin.getByRole('button', { name: 'Save password' }).click();
  await admin.getByText('Password saved. You can sign in now.').waitFor();
  await admin.getByRole('link', { name: 'Administrator sign-in' }).click();
  await admin.goto(baseURL + '/admin/login');
  await admin.getByLabel('Email address').fill('college-admin@fixtures.test');
  await admin.getByLabel('Password', { exact: true }).fill(fixtureStaffPassword);
  await admin.getByRole('button', { name: 'Sign in', exact: true }).click();
  await admin.getByLabel('Email code').waitFor();
  await admin.getByLabel('Email code').fill(await staffLoginCode('college-admin@fixtures.test'));
  await admin.getByRole('button', { name: 'Verify and continue' }).click();
  await admin.getByRole('button', { name: 'Skip for now' }).click();
  await admin.getByRole('heading', { name: 'Faculty administration' }).waitFor();
  assert.equal(await admin.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), true);
  await admin.getByRole('button', { name: 'Domains' }).click();
  const domains = admin.locator('section').filter({ has: admin.getByRole('heading', { name: 'College email domains' }) });
  await domains.getByLabel('Domain').fill('local.edu');
  await domains.getByRole('button', { name: 'Add domain' }).click();
  await admin.getByText('College domain added. Students can now verify with addresses from this domain.').waitFor();
  await admin.getByRole('button', { name: 'Departments' }).click();
  const departments = admin.locator('section').filter({ has: admin.getByRole('heading', { name: 'Departments' }) });
  await departments.getByLabel('Department name').fill('Computer Science');
  await departments.getByLabel('Slug').fill('computer-science');
  await departments.getByRole('button', { name: 'Add department' }).click();
  await admin.getByText('Department created. Faculty options are refreshed.').waitFor();
  await admin.getByRole('button', { name: 'Faculty' }).click();
  return admin;
}

async function runPhase8A(browser, baseURL, student, admin) {
  const faculty = {};
  for (const [role, name] of [['instructor', 'Browser Instructor'], ['reviewer', 'Browser Reviewer']]) {
    const email = role + '@fixtures.test';
    const invite = admin.locator('section').filter({ has: admin.getByRole('heading', { name: 'Invite faculty' }) });
    await invite.getByLabel('Full name').fill(name);
    await invite.getByLabel('Email address').fill(email);
    await invite.getByLabel('Academic title').fill('Instructor');
    await invite.getByLabel('Department').selectOption({ label: 'Computer Science' });
    await invite.getByRole('button', { name: 'Send setup email' }).click();
    await admin.getByRole('heading', { name }).waitFor();
    const page = await browser.newPage({ viewport: { width: 390, height: 844 } });
    await page.goto(await staffSetupURL(email));
    await page.getByLabel('New password').fill(fixtureStaffPassword);
    await page.getByLabel('Confirm password').fill(fixtureStaffPassword);
    await page.getByRole('button', { name: 'Save password' }).click();
    await page.getByText('Password saved. You can sign in now.').waitFor();
    await page.getByRole('link', { name: 'Faculty sign-in' }).click();
    await page.getByLabel('Email address').fill(email);
    await page.getByLabel('Password', { exact: true }).fill(fixtureStaffPassword);
    await page.getByRole('button', { name: 'Sign in', exact: true }).click();
    const projectList = page.waitForResponse(response => new URL(response.url()).pathname === '/api/v1/academic/projects');
    await page.getByRole('button', { name: 'Accept and continue' }).click();
    await page.getByRole('heading', { name: 'Guide campus research and project work' }).waitFor();
    assert.equal((await projectList).status(), 200);
    faculty[role] = page;
  }
  const { instructor, reviewer } = faculty;
  const facultyNav = instructor.getByRole('navigation', { name: 'Faculty workspace' });
  await facultyNav.getByRole('link', { name: 'Security' }).click();
  await verifyNewAuthenticator(instructor);
  await facultyNav.getByRole('link', { name: 'Programs & reviews' }).click();
  await instructor.getByRole('heading', { name: 'Campus programs and research' }).waitFor();

  const course = instructor.locator('form').filter({ has: instructor.getByRole('button', { name: 'Create course' }) });
  await course.getByLabel('Course code').fill('CS-OS');
  await course.getByLabel('Course title').fill('Operating Systems');
  await course.getByRole('button', { name: 'Create course' }).click();
  await instructor.getByRole('combobox', { name: 'Selected course' })
    .locator('option', { hasText: 'Operating Systems' }).waitFor({ state: 'attached' });
  assert.equal(await instructor.locator('a a').count(), 0, 'staff shell must not render nested links');

  const otherCourses = await reviewer.evaluate(() => fetch('/api/v1/academic/courses').then(response => response.json()));
  assert.deepEqual(otherCourses.data.items, [], 'faculty only see courses in their scope');

  await student.goto(baseURL + '/account/profile');
  await student.getByLabel('Course of study').fill('BTech');
  await student.getByLabel('Current year').fill('3');
  await student.getByLabel('Semester').fill('7');
  await student.getByRole('button', { name: 'Save profile' }).click();
  await student.getByText('Your profile and consent choices are saved.').waitFor();
  await instructor.close();
  await reviewer.close();
  await admin.close();
  console.log('College administrator setup, faculty mail and MFA, course creation and scope, and student profile editing passed');
}

async function enrollTestingStudent(browser, baseURL) {
  const page = await browser.newPage({ viewport: { width: 320, height: 780 } });
  await page.goto(baseURL + '/signup');
  await page.getByRole('link', { name: /Continue with GitHub/ }).click();
  await page.getByRole('heading', { name: 'Set up your PeerGit account' }).waitFor();
  await page.locator('input[type="checkbox"]').nth(0).check();
  await page.locator('input[type="checkbox"]').nth(1).check();
  await page.getByRole('button', { name: 'Save profile' }).click();
  await page.getByText('Your profile and consent choices are saved.').waitFor();
  const email = `tester-${randomBytes(3).toString('hex')}@local.edu`;
  await page.getByRole('textbox', { name: 'Campus email', exact: true }).fill(email);
  await page.getByRole('button', { name: 'Send verification email' }).click();
  let confirmation;
  const deadline = Date.now() + 20_000;
  while (!confirmation && Date.now() < deadline) {
    const mail = await fetch('http://127.0.0.1:8025/view/latest.txt?query=' + encodeURIComponent('to:' + email));
    if (mail.ok) confirmation = /https?:\/\/[^\s<>]+\/onboarding\/verify#token=[A-Za-z0-9_-]+/.exec(await mail.text())?.[0];
    if (!confirmation) await new Promise(resolve => setTimeout(resolve, 500));
  }
  assert(confirmation, 'the second student received a campus verification link');
  await page.goto(confirmation);
  await page.getByRole('button', { name: 'Confirm campus email' }).click();
  await page.getByText('Campus email verified.').waitFor();
  return page;
}

async function runCampusTesting(browser, baseURL, author) {
  const tester = await enrollTestingStudent(browser, baseURL);
  const demoURL = 'https://workshop.example.org/signup';
  let fixed = false;
  await tester.context().route(demoURL, route => route.fulfill({ contentType: 'text/html', body: `<!doctype html>
    <html lang="en"><title>Workshop registration</title>
    <form onsubmit="document.getElementById('complete').hidden=false; return false">
      <label>Email <input type="email" required></label>
      <button ${fixed ? '' : 'tabindex="-1"'}>Register</button>
      <p id="complete" hidden>Registration complete</p>
    </form></html>` }));
  async function tryDemo(shouldWork) {
    const opened = tester.context().waitForEvent('page');
    const link = tester.getByRole('link', { name: 'Try the app' });
    await link.focus();
    await tester.keyboard.press('Enter');
    const demo = await opened;
    await demo.getByRole('textbox', { name: 'Email' }).fill('fixture@example.test');
    await demo.keyboard.press('Tab');
    assert.equal(await demo.evaluate(() => document.activeElement.textContent.trim() === 'Register'), shouldWork);
    if (shouldWork) {
      await demo.keyboard.press('Enter');
      await demo.getByText('Registration complete').waitFor();
    }
    await demo.close();
  }
  async function exercise(title, projectID) {
    fixed = false;
    if (projectID) {
      await author.goto(`${baseURL}/projects/${projectID}?tab=testing`);
      await author.locator(`a[href="/app-posts/new?project=${projectID}"]`).click();
    } else {
      await author.goto(baseURL + '/feed');
      await author.getByRole('link', { name: 'Ask classmates to test' }).click();
    }
    await author.getByLabel('Title', { exact: true }).fill(title);
    await author.getByLabel('Live demo URL').fill(demoURL);
    await author.getByLabel('What should classmates try?').fill('Register using only a keyboard.');
    await author.getByRole('button', { name: 'Publish app post' }).click();
    await author.getByRole('heading', { name: title }).waitFor();
    const postURL = author.url();
    assert(/^\/app-posts\/[0-9a-f-]{36}$/.test(new URL(postURL).pathname));
    await tester.goto(baseURL + '/feed');
    const card = tester.locator('article').filter({ has: tester.getByRole('link', { name: title, exact: true }) });
    await card.getByText('Needs testers').waitFor();
    await card.getByRole('link', { name: title, exact: true }).click();
    await tester.getByText('workshop.example.org · opens in a new tab').waitFor();
    assert(await tester.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth));
    await tryDemo(false);
    await tester.getByRole('combobox', { name: 'Result', exact: true }).selectOption('got_stuck');
    await tester.getByLabel('What happened?').fill('The Register button is skipped with Tab.');
    await tester.getByRole('button', { name: 'Submit feedback' }).click();
    await tester.getByRole('heading', { name: 'Feedback and retests' }).waitFor();
    await author.goto(postURL);
    const authorThread = author.locator('details').filter({ hasText: 'Got stuck' }).first();
    await authorThread.locator('summary').first().click();
    await authorThread.getByLabel('Reply', { exact: true }).fill('I can reproduce that with the keyboard.');
    await authorThread.getByRole('button', { name: 'Send reply' }).click();
    await authorThread.getByText('I can reproduce that with the keyboard.').waitFor();
    fixed = true;
    const retestForm = authorThread.locator('form').filter({ has: author.getByRole('button', { name: 'Request retest' }) });
    await retestForm.getByLabel('What changed? (optional)').fill('The Register button is now reachable by Tab.');
    if (projectID) await retestForm.getByLabel('GitHub issue or pull request (optional)').fill('https://github.com/fixture/workshop-browser/pull/42');
    await retestForm.getByRole('button', { name: 'Request retest' }).click();
    await authorThread.getByText('Retest requested · Round 1').waitFor();
    await tester.goto(postURL);
    const testerThread = tester.getByRole('region', { name: 'Testing feedback' }).locator(':scope > details');
    await testerThread.locator('summary').first().click();
    await testerThread.getByText('The Register button is now reachable by Tab.').waitFor();
    if (projectID) assert.equal(await testerThread.getByRole('link', { name: 'Related GitHub record' }).getAttribute('href'), 'https://github.com/fixture/workshop-browser/pull/42');
    await tryDemo(true);
    await testerThread.getByRole('button', { name: 'Fixed for me' }).click();
    await testerThread.getByText('Fixed for me · Round 1').waitFor();
    await author.getByRole('button', { name: 'Close app post' }).click();
    await author.getByText('New feedback is closed.', { exact: false }).waitFor();
    if (projectID) {
      await author.goto(`${baseURL}/projects/${projectID}?tab=settings`);
      await author.getByRole('button', { name: 'Make private' }).click();
      await author.getByText('Project made private.', { exact: false }).waitFor();
      await tester.goto(postURL);
      await tester.getByRole('heading', { name: title }).waitFor();
      assert.equal(await tester.getByRole('link', { name: 'workshop-browser', exact: true }).count(), 0);
      await tester.locator('details').filter({ hasText: 'Fixed for me' }).first().locator('summary').first().click();
      await tester.getByText('Fixed for me · Round 1').waitFor();
      assert.equal(await tester.getByRole('link', { name: 'Related GitHub record' }).count(), 0);
    }
  }

  try {
    await exercise('URL-only workshop test');
    console.log('URL-only campus testing and keyboard retest passed');
    await author.route('https://github.com/apps/peergit-browser-fixture/installations/new?*', async route => {
      const state = new URL(route.request().url()).searchParams.get('state');
      await route.fulfill({ status: 302, headers: { location: `${baseURL}/api/v1/github/installations/callback?installation_id=170002&state=${encodeURIComponent(state)}` } });
    });
    await author.goto(baseURL + '/account/github');
    await author.getByRole('button', { name: 'Connect GitHub repository App', exact: true }).first().click();
    await author.getByRole('button', { name: 'Add to My Projects' }).click();
    await author.getByRole('heading', { name: 'workshop-browser', exact: true }).waitFor();
    const projectID = new URL(author.url()).pathname.split('/').at(-1);
    const project = await author.evaluate(async (id) => (await (await fetch('/api/v1/projects/' + id)).json()).data.project, projectID);
    assert.equal(project.lifecycle, 'active');
    assert.equal(project.visibility, 'private');
    await author.goto(`${baseURL}/projects/${projectID}?tab=settings`);
    await author.getByRole('button', { name: 'Share with campus' }).click();
    await author.getByText('Project published to your campus.').waitFor();
    await exercise('GitHub-linked workshop test', projectID);
    console.log('Two verified students completed URL-only and GitHub-linked retests with keyboard testing and project access withdrawal');
  } finally {
    await tester.close();
  }
}

(async () => {
  const browser = await chromium.launch({ headless: true, ...(process.env.CI ? {} : { channel: 'msedge' }) });
  const baseURL = process.env.PEERGIT_WEB_URL || 'http://127.0.0.1:3000';
  const githubProviderPort = Number(process.env.PEERGIT_FAKE_GITHUB_PORT || 8090);
  const providerOrigin = `http://127.0.0.1:${githubProviderPort}`;
  const identities = new Map();
  let repositoryOwner;
  const workshopRepo = { id: 170003, full_name: 'fixture/workshop-browser', default_branch: 'main',
    visibility: 'public', private: false, permissions: { admin: true }, topics: [] };
  const provider = createServer(async (request, response) => {
    const url = new URL(request.url, providerOrigin);
    if (url.pathname === '/login/oauth/authorize') {
      const redirect = new URL(url.searchParams.get('redirect_uri'));
      const code = randomBytes(20).toString('hex');
      const id = Number(BigInt(`0x${randomBytes(6).toString('hex')}`));
      const user = url.searchParams.get('client_id') === 'peergit-e2e-repository-client' && repositoryOwner
        ? repositoryOwner : { id, login: `test_${id}`, email: `github-${id}@users.noreply.test` };
      identities.set(code, { ...user, challenge: url.searchParams.get('code_challenge') });
      redirect.searchParams.set('code', code);
      redirect.searchParams.set('state', url.searchParams.get('state'));
      response.writeHead(302, { Location: redirect.toString() }).end();
      return;
    }
    if (url.pathname === '/login/oauth/access_token' && request.method === 'POST') {
      let body = '';
      for await (const chunk of request) body += chunk;
      const form = new URLSearchParams(body);
      const identity = identities.get(form.get('code'));
      const challenge = createHash('sha256').update(form.get('code_verifier') ?? '').digest('base64url');
      if (!identity || identity.challenge !== challenge) {
        response.writeHead(400, { 'Content-Type': 'application/json' }).end(JSON.stringify({ error: 'invalid_grant' }));
        return;
      }
      response.writeHead(200, { 'Content-Type': 'application/json' }).end(JSON.stringify({ access_token: form.get('code'), token_type: 'bearer' }));
      return;
    }
    const match = /^Bearer (.+)$/.exec(request.headers.authorization ?? '');
    const identity = match && identities.get(match[1]);
    if (identity && url.pathname === '/user') {
      response.writeHead(200, { 'Content-Type': 'application/json' }).end(JSON.stringify({ id: identity.id, login: identity.login, name: `Test Student ${identity.id}` }));
      return;
    }
    if (identity && url.pathname === '/user/emails') {
      response.writeHead(200, { 'Content-Type': 'application/json' }).end(JSON.stringify([{ email: identity.email, primary: true, verified: true }]));
      return;
    }
    const fixtures = {
      '/app/installations/170002': { id: 170002, account: { id: 170004, login: 'fixture' }, target_type: 'User', repository_selection: 'selected', permissions: { contents: 'read' } },
      '/app/installations/170002/access_tokens': { token: 'synthetic-workshop-installation-token' },
      '/user/installations': { installations: [{ id: 170002 }] },
      '/user/installations/170002/repositories': { repositories: [workshopRepo] },
      '/repos/fixture/workshop-browser': workshopRepo,
      '/repos/fixture/workshop-browser/commits': [],
      '/repos/fixture/workshop-browser/issues': [],
      '/repos/fixture/workshop-browser/pulls': [],
      '/repos/fixture/workshop-browser/branches': [],
      '/repos/fixture/workshop-browser/languages': { JavaScript: 64 },
    };
    if (Object.hasOwn(fixtures, url.pathname)) {
      response.writeHead(200, { 'Content-Type': 'application/json' }).end(JSON.stringify(fixtures[url.pathname]));
      return;
    }
    response.writeHead(404).end();
  });
  await new Promise((resolve, reject) => { provider.once('error', reject); provider.listen(githubProviderPort, '127.0.0.1', resolve); });
  try {
    for (const viewport of [{ width: 1280, height: 900 }, { width: 390, height: 844 }, { width: 320, height: 700 }]) {
      const page = await browser.newPage({ viewport });
      let publicItems = [];
      await page.route('**/readyz', route => route.fulfill({ status: 200, headers: { 'X-Request-ID': 'phase1-browser-check' }, body: '{}' }));
      await page.route('**/api/v1/session', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { authenticated: false } }) }));
      await page.route('**/api/v1/projects**', route => {
        const term = new URL(route.request().url()).searchParams.get('q') || '';
        const items = term ? publicItems.filter(item => item.title.toLowerCase().includes(term.toLowerCase())) : publicItems;
        return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { items, next_cursor: '' } }) });
      });
      await page.emulateMedia({ colorScheme: 'light' });
      await page.goto(baseURL);
      assert.equal(await page.evaluate(() => window.innerWidth), viewport.width);
      assert(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), 'horizontal overflow');
      assert(await page.evaluate(() => [...document.querySelectorAll('input,select,textarea')].every(element => element.labels.length > 0)), 'missing form label');
      await page.keyboard.press('Tab');
      assert.equal((await page.evaluate(() => document.activeElement.textContent)).trim(), 'Skip to content');
      await page.keyboard.press('Enter');
      assert.equal(await page.evaluate(() => location.hash), '#main-content');
      await page.getByRole('heading', { name: /Build something\s*worth sharing/ }).waitFor();
      assert.equal(await page.evaluate(() => document.documentElement.dataset.theme || 'system'), 'system');
      assert.equal(await page.getByRole('combobox', { name: 'Appearance' }).count(), 0, 'direct pages should use theme toggle button instead of dropdown');
      const toggle = page.getByRole('button', { name: 'Toggle color theme' });
      await toggle.click();
      await page.waitForFunction(() => document.documentElement.dataset.theme === 'dark');
      await page.waitForFunction(() => document.querySelector('link[rel=manifest]').getAttribute('href') === '/manifest-dark.json');
      assert.equal(await page.locator('link[rel=icon]').getAttribute('href'), '/icons/favicon-dark.ico');
      await page.reload();
      await page.waitForFunction(() => document.documentElement.dataset.theme === 'dark');
      await toggle.click();
      await page.waitForFunction(() => document.documentElement.dataset.theme === 'light');
      await page.waitForFunction(() => document.querySelector('link[rel=manifest]').getAttribute('href') === '/manifest-light.json');
      assert.equal(await page.locator('link[rel=icon]').getAttribute('href'), '/icons/favicon-light.ico');
      const selectedManifest = await page.request.get(baseURL + '/manifest-light.json');
      assert.equal(selectedManifest.ok(), true);
      assert.equal((await selectedManifest.json()).icons[0].src, '/icons/icon-192-light.png');
      const readyStatus = page.locator('.service-status');
      await readyStatus.getByText('Local API is ready').waitFor();
      assert.match(await readyStatus.textContent(), /Request ID: phase1-browser-check/);
      await page.getByRole('heading', { name: 'Be the first to share a public project' }).waitFor();
      assert.equal(await page.getByRole('searchbox', { name: 'Search projects' }).count(), 0, 'homepage hides search when zero public projects exist');
      publicItems = [{ id: 'sample-pub', title: 'Campus Transit Board', summary: 'Live arrivals', project_type: 'civic_campus', visibility: 'public', recruiting: true, skills: ['Go'] }];
      await page.reload();
      const search = page.getByRole('searchbox', { name: 'Search projects' });
      await search.fill('robotics');
      await page.getByRole('button', { name: 'Search' }).click();
      await page.getByRole('heading', { name: 'No public projects found for “robotics”' }).waitFor();
      await page.close();
      console.log(`Walkthrough passed at ${viewport.width} × ${viewport.height}`);
    }
    const settingsTheme = await browser.newPage({ viewport: { width: 1280, height: 900 } });
    await settingsTheme.emulateMedia({ colorScheme: 'dark' });
    await settingsTheme.route('**/api/v1/session', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { authenticated: true, portal: 'student', user: { id: 'theme-student', display_name: 'Theme Student', account_type: 'unverified' } } }) }));
    await settingsTheme.route('**/api/v1/me', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { id: 'theme-student', college_id: '', campus_status: 'unverified', email: 'theme@users.noreply.test', display_name: 'Theme Student', account_type: 'unverified', profile: {}, skills: [], consents: [], campus_admin: false, mfa_enabled: false } }) }));
    await settingsTheme.goto(`${baseURL}/account/settings`);
    const appearance = settingsTheme.getByRole('combobox', { name: 'Appearance' });
    for (const theme of ['dark', 'light', 'system']) {
      await appearance.selectOption(theme);
      const expected = theme === 'system' ? 'dark' : theme;
      await settingsTheme.waitForFunction(expected => document.querySelector('link[rel=manifest]').getAttribute('href') === '/manifest-' + expected + '.json', expected);
      await settingsTheme.reload();
      await settingsTheme.waitForFunction(theme => (document.documentElement.dataset.theme || 'system') === theme, theme);
    }
    await settingsTheme.close();

    const unavailable = await browser.newPage();
    await unavailable.route('**/readyz', route => route.fulfill({ status: 503, headers: { 'X-Request-ID': 'phase1-unavailable-check' }, body: '{}' }));
    await unavailable.route('**/api/v1/session', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { authenticated: false } }) }));
    await unavailable.route('**/api/v1/projects**', route => route.fulfill({ status: 502, contentType: 'text/html', body: '<!DOCTYPE html><html><body>Bad Gateway</body></html>' }));
    await unavailable.goto(baseURL);
    const unavailableStatus = unavailable.locator('.service-status');
    await unavailableStatus.getByText('The API is unavailable. You can still explore this preview.').waitFor();
    assert.match(await unavailableStatus.textContent(), /Request ID: phase1-unavailable-check/);
    await unavailable.getByRole('alert').getByText("Couldn't fetch public projects right now").waitFor();
    await unavailable.close();
    console.log('Service-unavailable state passed');

    const previews = await browser.newPage({ viewport: { width: 390, height: 844 } });
    await previews.route('**/api/v1/portfolio/example-student', route => route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({
        data: {
          handle: 'example-student',
          display_name: 'Example Student',
          headline: 'Computer science student',
          bio: 'A fictional portfolio for the browser walkthrough.',
          audience: 'public',
          items: [],
        },
      }),
    }));
    for (const [path, heading, laterPhase] of [
      ['/u/example-student', 'Example Student', false],
      ['/campus/overview', 'Campus overview', true],
      ['/campus/reports', 'Campus reports and safety', false],
    ]) {
      await previews.goto(baseURL + path);
      await previews.getByRole('heading', { level: 1, name: heading }).waitFor();
      if (laterPhase) {
        await previews.getByText('Will get implemented in a later phase', { exact: false }).first().waitFor();
      }
      assert(await previews.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), `horizontal overflow on ${path}`);
    }
    await previews.close();

    const phase6 = await browser.newPage({ viewport: { width: 320, height: 780 } });
    await phase6.route('**/api/v1/session', route => route.fulfill({
      json: {
        data: {
          authenticated: true,
          csrf_token: 'phase6-csrf',
          user: { id: 'phase6-user', display_name: 'Fixture User' },
        },
      },
    }));
    for (const path of [
      '**/api/v1/academic/terms',
      '**/api/v1/academic/courses',
      '**/api/v1/academic/cohorts',
      '**/api/v1/academic/faculty',
      '**/api/v1/academic/projects',
      '**/api/v1/academic/assignments',
      '**/api/v1/academic/calls',
      '**/api/v1/academic/program-cohorts',
      '**/api/v1/projects**',
    ]) {
      await phase6.route(path, route => route.fulfill({ json: { data: { items: [] } } }));
    }
    await phase6.route('**/api/v1/academic/digest', route => route.fulfill({
      json: {
        data: {
          cadence: 'weekly',
          summary: { assignments_due: 0, reviews_pending: 0 },
        },
      },
    }));
    for (const [path, title] of [
      ['/faculty', 'Faculty access'],
      ['/academics', 'Course schedules and assignments'],
      ['/programs', 'Campus programs and research'],
    ]) {
      await phase6.goto(baseURL + path);
      await phase6.getByRole('heading', { level: 1, name: title }).waitFor();
      assert(
        await phase6.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth),
        `Phase 6 horizontal overflow on ${path}`,
      );
      assert(
        await phase6.evaluate(() => [...document.querySelectorAll('input:not([type="hidden"]),select,textarea')].every(element => element.labels.length > 0)),
        `Phase 6 form label missing on ${path}`,
      );
      await phase6.emulateMedia({ colorScheme: 'dark' });
      await phase6.waitForFunction(
        () => document.documentElement.getAttribute('data-resolved-theme') === 'dark',
      );
    }
    for (const retired of ['/mentorship', '/admin/academic-reviews', '/academics/pbl', '/faculty/pbl',
      '/faculty/pbl/registrations', '/faculty/reviews', '/campus/pbl', '/preview/native',
      '/api/v1/academic/pbl', '/api/v1/pbl/git/example.git/info/refs']) {
      assert.equal((await phase6.goto(baseURL + retired)).status(), 404, `${retired} is retired`);
    }
    await phase6.close();

    const workspace = await browser.newPage({ viewport: { width: 320, height: 700 } });
    await workspace.route('**/api/v1/session', route => route.fulfill({ json: { data: { authenticated: false } } }));
    await workspace.route('**/api/v1/my/projects', route => route.fulfill({ json: { data: { items: [] } } }));
    await workspace.goto(`${baseURL}/home`);
    await workspace.getByRole('heading', { name: 'Student workspace' }).waitFor();
    for (const [label, path] of [
      ['Open inbox', '/inbox'],
      ['Open my projects', '/projects'],
      ['Open messages', '/messages'],
      ['Open campus feed', '/feed'],
      ['Open academic work', '/academics'],
      ['Browse campus programs', '/programs'],
    ]) {
      assert.equal(await workspace.getByRole('link', { name: label }).getAttribute('href'), path);
    }
    assert.equal(await workspace.getByRole('link', { name: /mentorship|faculty|review queue/i }).count(), 0);
    assert.equal(await workspace.getByText('Will get implemented in a later phase').count(), 0);
    assert(await workspace.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth));
    await workspace.goto(`${baseURL}/preview`);
    for (const path of ['/home', '/inbox', '/projects/sample/work', '/u/example-student']) {
      assert.equal(await workspace.locator(`main a[href="${path}"]`).count(), 0);
    }
    await workspace.getByRole('link', { name: /Campus reporting preview/ }).waitFor();
    await workspace.close();

    const collaboration = await browser.newPage({ viewport: { width: 390, height: 844 } });
    const workProjectID = 'sample-work';
    const sampleTask = { id: 'task-1', title: 'Write onboarding guide', description: 'Keep this task small.', status: 'todo', priority: 'normal', milestone_id: null, milestone_title: null, assignee_ids: ['student-1'], assignee_names: ['Test Student'], version: 1, due_at: null, can_edit: true };
    const sampleUpdate = { id: 'update-1', author_id: 'student-1', author_name: 'Test Student', body: '<script>window.__peerGitXSS = true</script>Progress is on track.', audience: 'members', version: 1, reaction_count: 0, comment_count: 0, created_at: '2026-11-26T10:00:00Z' };
    await collaboration.route('**/api/v1/session', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { authenticated: true, csrf_token: 'work-csrf', user: { id: 'student-1', display_name: 'Test Student', college_id: 'campus-1', terms_accepted: true, privacy_accepted: true } } }) }));
    await collaboration.route(`**/api/v1/projects/${workProjectID}`, route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { project: { id: workProjectID, title: 'Campus Transit Board', summary: 'A student team project', visibility: 'campus', lifecycle: 'active' }, viewer_role: 'owner' } }) }));
    await collaboration.route('**/api/v1/me/saved-projects', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { items: [] } }) }));
    await collaboration.route(`**/api/v1/projects/${workProjectID}/updates`, async route => {
      if (route.request().method() === 'POST') {
        const body = route.request().postDataJSON();
        sampleUpdate.body = body.body; sampleUpdate.audience = body.audience; sampleUpdate.version += 1;
        await route.fulfill({ status: 201, contentType: 'application/json', body: JSON.stringify({ data: { id: sampleUpdate.id } }) });
      } else await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { items: [sampleUpdate] } }) });
    });
    await collaboration.route(`**/api/v1/projects/${workProjectID}/tasks**`, async route => {
      if (route.request().method() === 'PATCH') {
        const body = route.request().postDataJSON(); assert.equal(body.version, sampleTask.version);
        Object.assign(sampleTask, { status: body.status, version: sampleTask.version + 1 });
        await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { id: sampleTask.id, version: sampleTask.version, status: sampleTask.status } }) });
      } else if (route.request().method() === 'POST') {
        await route.fulfill({ status: 201, contentType: 'application/json', body: JSON.stringify({ data: { id: 'new-task', version: 1 } }) });
      } else await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { items: [sampleTask] } }) });
    });
    for (const section of ['milestones', 'discussions']) await collaboration.route(`**/api/v1/projects/${workProjectID}/${section}`, route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { items: [] } }) }));
    await collaboration.goto(`${baseURL}/projects/${workProjectID}/work`);
    await collaboration.getByRole('heading', { name: 'Team work' }).waitFor();
    assert.equal(await collaboration.locator('script').filter({ hasText: '__peerGitXSS' }).count(), 0, 'update body must be text, never executable markup');
    await collaboration.getByRole('tab', { name: /Tasks/ }).click();
    const taskCard = collaboration.getByRole('article', { name: /Write onboarding guide/ });
    await taskCard.focus();
    await taskCard.press('ArrowRight');
    await collaboration.waitForFunction(() => document.querySelector('select[aria-label="Status for Write onboarding guide"]')?.value === 'in_progress');
    assert.equal(await collaboration.getByLabel('Status for Write onboarding guide').inputValue(), 'in_progress');
    assert(await collaboration.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), 'collaboration task board overflowed on mobile');
    await collaboration.getByRole('tab', { name: 'Updates' }).click();
    await collaboration.getByText('Progress is on track.', { exact: false }).waitFor();
    assert.equal(await collaboration.evaluate(() => (window).__peerGitXSS ?? false), false, 'script-like update text must not execute');
    await collaboration.setViewportSize({ width: 320, height: 700 });
    assert(await collaboration.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), 'collaboration page overflowed at 320 px');
    await collaboration.close();
    console.log('Phase 5A collaboration board, keyboard movement, and safe text rendering passed');
    if (process.env.PHASE5A_ONLY) return;

    const inbox = await browser.newPage({ viewport: { width: 390, height: 844 } });
    await inbox.addInitScript(() => {
      window.inboxStreamsOpened = 0;
      window.EventSource = class extends window.EventSource {
        constructor(...args) {
          super(...args);
          window.inboxStreamsOpened++;
        }
      };
    });
    let inboxRead = false;
    await inbox.route('**/api/v1/session', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { authenticated: true, csrf_token: 'notifications-csrf', user: { id: 'student-1', display_name: 'Test Student', college_id: 'campus-1', terms_accepted: true, privacy_accepted: true } } }) }));
    await inbox.route('**/api/v1/notifications/stream*', route => route.abort());
    await inbox.route('**/api/v1/notifications**', route => {
      if (new URL(route.request().url()).pathname.endsWith('/stream')) return route.abort();
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { items: inboxRead ? [] : [{ id: 'notice-1', sequence: 1, category: 'project_activity', event_type: 'project.update.created', title: 'New project update', body: 'There is new activity in a project you can access.', project_id: 'project-1', created_at: '2026-11-26T10:00:00Z' }], next_cursor: 0, unread_count: inboxRead ? 0 : 1, last_sequence: 1 } }) });
    });
    await inbox.route('**/api/v1/notifications/read-all', async route => { inboxRead = true; await route.fulfill({ status: 204 }); });
    await inbox.route('**/api/v1/notifications/*/read', async route => { inboxRead = true; await route.fulfill({ status: 204 }); });
    const inboxNavigation = await inbox.goto(`${baseURL}/inbox`);
    assert.equal(inboxNavigation?.status(), 200, 'notification inbox page should load');
    await inbox.getByRole('heading', { level: 1, name: 'Inbox' }).waitFor();
    await inbox.getByRole('heading', { name: 'New project update' }).waitFor();
    await inbox.getByRole('status').getByText('Live updates reconnecting').waitFor();
    await inbox.waitForFunction(() => window.inboxStreamsOpened === 1);
    await inbox.getByRole('tab', { name: /Unread/ }).click();
    await inbox.getByRole('button', { name: 'Mark all read' }).click();
    await inbox.getByRole('heading', { name: 'You’re all caught up' }).waitFor();
    assert.equal(await inbox.evaluate(() => window.inboxStreamsOpened), 1, 'filtering and refreshing should keep the existing inbox stream');
    assert(await inbox.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), 'notification inbox overflowed on mobile');
    await inbox.setViewportSize({ width: 320, height: 700 });
    assert(await inbox.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), 'notification inbox overflowed at 320 px');
    await inbox.close();

    const notificationSettings = await browser.newPage({ viewport: { width: 390, height: 844 } });
    let projectEmail = false;
    await notificationSettings.route('**/api/v1/session', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { authenticated: true, csrf_token: 'settings-csrf', user: { id: 'student-1', display_name: 'Test Student', college_id: 'campus-1', terms_accepted: true, privacy_accepted: true } } }) }));
    await notificationSettings.route('**/api/v1/me', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { id: 'student-1', college_id: 'campus-1', email: 'student@example.test', display_name: 'Test Student', account_type: 'campus', profile: {}, skills: [], consents: [], campus_admin: false, mfa_enabled: false } }) }));
    await notificationSettings.route('**/api/v1/notifications/preferences', async route => {
      if (route.request().method() === 'PUT') { projectEmail = route.request().postDataJSON().email.project_activity; await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { email: { applications: true, project_activity: projectEmail }, in_app: true } }) }); }
      else await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { email: { applications: true, project_activity: projectEmail }, in_app: true } }) });
    });
    await notificationSettings.goto(`${baseURL}/account/settings`);
    const activityEmail = notificationSettings.locator('input[type="checkbox"]');
    await activityEmail.waitFor();
    await activityEmail.check();
    await notificationSettings.getByRole('status').getByText('Preference saved.').waitFor();
    await notificationSettings.close();
    console.log('Phase 5B inbox, replay reconnect state, mobile reflow, and email preferences passed');
    if (process.env.PHASE5B_ONLY) return;

    const campusExplore = await browser.newPage({ viewport: { width: 390, height: 844 } });
    await campusExplore.route('**/api/v1/session', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { authenticated: true, csrf_token: 'phase5c-csrf', user: { id: 'student-1', display_name: 'Test Student', college_id: 'campus-1', terms_accepted: true, privacy_accepted: true } } }) }));
    await campusExplore.route('**/api/v1/projects**', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { items: [] } }) }));
    await campusExplore.route('**/api/v1/search**', async route => {
      const query = new URL(route.request().url()).searchParams.get('q');
      if (!query) {
        return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { projects: [], roles: [], people: [] } }) });
      }
      assert.equal(query, 'Campus Transit');
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: {
        projects: [{ id: 'campus-project', title: 'Campus Transit Board', summary: 'A campus routing project', project_type: 'civic_campus', visibility: 'campus', recruiting: true, skills: ['Go'] }],
        roles: [{ id: 'campus-project', role_id: 'role-1', title: 'Route mapper', summary: 'Map service routes', project_title: 'Campus Transit Board', difficulty: 'beginner', good_first_task: true, prerequisite_skills: [] }],
        people: [{ id: 'student-2', handle: 'sam', display_name: 'Sam Student', headline: 'Transit data', skills: ['Go'] }],
      } }) });
    });
    await campusExplore.goto(`${baseURL}/explore`);
    await campusExplore.getByRole('button', { name: 'My campus' }).click();
    await campusExplore.getByRole('searchbox', { name: 'Search campus work and people' }).fill('Campus Transit');
    await campusExplore.getByRole('button', { name: 'Search', exact: true }).click();
    await campusExplore.getByRole('heading', { name: 'Campus Transit Board' }).waitFor();
    await campusExplore.getByRole('heading', { name: 'Open roles' }).waitFor();
    await campusExplore.getByRole('heading', { name: 'Students' }).waitFor();
    assert(await campusExplore.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), 'campus search overflowed on mobile');
    await campusExplore.setViewportSize({ width: 320, height: 700 });
    assert(await campusExplore.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), 'campus search overflowed at 320 px');
    await campusExplore.close();

    const campusAdmin = await browser.newPage({ viewport: { width: 390, height: 844 } });
    await campusAdmin.route('**/api/v1/session', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { authenticated: true, user: { id: 'admin-1', display_name: 'Campus Admin', college_id: 'campus-1', campus_admin: true } } }) }));
    await campusAdmin.route('**/api/v1/campus/insights/wacp', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: {
      metric: 'Weekly Active Collaborative Projects', value: 6, freshness_at: '2026-11-26T10:00:00Z',
      sources: ['project_update', 'task_transition'], descriptive_only: true,
    } }) }));
    await campusAdmin.goto(`${baseURL}/campus/overview`);
    const liveSummary = campusAdmin.getByRole('region', { name: 'Weekly active collaborating projects' });
    await liveSummary.getByText('Descriptive aggregate').waitFor();
    assert.equal(await liveSummary.getByText('Will get implemented in a later phase').count(), 0);
    const cohortPreview = campusAdmin.getByRole('heading', { name: 'Cohort reporting preview' }).locator('..');
    await cohortPreview.getByText('Will get implemented in a later phase').waitFor();
    await campusAdmin.getByText('This is not a student score or grade.').waitFor();
    await campusAdmin.close();

    const messageInbox = await browser.newPage({ viewport: { width: 390, height: 844 } });
    await messageInbox.route('**/api/v1/session', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { authenticated: true, user: { id: 'student-1', display_name: 'Test Student', college_id: 'campus-1' } } }) }));
    await messageInbox.route('**/api/v1/me/conversations', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { items: [{ id: 'conversation-1', context_type: 'project', project_id: 'campus-project', project_title: 'Campus Transit Board', last_message_at: '2026-11-26T10:00:00Z' }] } }) }));
    await messageInbox.goto(`${baseURL}/messages`);
    await messageInbox.getByRole('heading', { name: 'Messages', exact: true }).waitFor();
    assert.equal(await messageInbox.getByRole('link', { name: /Campus Transit Board/ }).getAttribute('href'), '/messages/conversation-1');
    await messageInbox.close();

    const campusFeed = await browser.newPage({ viewport: { width: 390, height: 844 } });
    let feedAccess = true;
    await campusFeed.route('**/api/v1/feed**', async route => {
      if (!feedAccess) return route.fulfill({ status: 403, contentType: 'application/json', body: JSON.stringify({ error: { message: 'Campus access changed.' } }) });
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { items: [{ id: 'update-1', project_id: 'campus-project', project_title: 'Campus Transit Board', actor_name: 'Sam Student', kind: 'update', summary: 'Shared campus progress', created_at: '2026-11-26T10:00:00Z' }], next_cursor: null } }) });
    });
    await campusFeed.goto(`${baseURL}/feed`);
    await campusFeed.getByText('Shared campus progress').waitFor();
    assert(await campusFeed.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), 'campus feed overflowed on mobile');
    feedAccess = false;
    await campusFeed.evaluate(() => window.dispatchEvent(new Event('focus')));
    await campusFeed.getByRole('alert').getByText('Campus access changed.').waitFor();
    assert.equal(await campusFeed.getByText('Shared campus progress').count(), 0, 'feed content should clear after campus access is withdrawn');
    await campusFeed.close();

    const conversation = await browser.newPage({ viewport: { width: 390, height: 844 } });
    let conversationAvailable = true;
    let conversationMessages = [{ id: 'message-1', sender_id: 'student-2', sender_name: 'Sam Student', body: 'Use the transit fixture branch.', created_at: '2026-11-26T10:00:00Z' }];
    await conversation.route('**/api/v1/session', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { csrf_token: 'phase5c-csrf', user: { id: 'student-1' } } }) }));
    await conversation.route('**/api/v1/conversations/conversation-1/messages**', async route => {
      if (!conversationAvailable) return route.fulfill({ status: 404, contentType: 'application/json', body: JSON.stringify({ error: { message: 'Conversation access changed.' } }) });
      if (route.request().method() === 'POST') {
        const input = route.request().postDataJSON();
        conversationMessages.push({ id: 'message-2', sender_id: 'student-1', sender_name: 'Test Student', body: input.body, created_at: '2026-11-26T10:01:00Z' });
        return route.fulfill({ status: 201, contentType: 'application/json', body: JSON.stringify({ data: { id: 'message-2' } }) });
      }
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { items: conversationMessages, context_type: 'project', project_id: 'campus-project', state: 'open', participants: [{ id: 'student-1', handle: 'test', display_name: 'Test Student' }, { id: 'student-2', handle: 'sam', display_name: 'Sam Student' }] } }) });
    });
    await conversation.route('**/api/v1/conversations/conversation-1/reports', async route => {
      assert.equal(route.request().postDataJSON().message_id, 'message-1');
      await route.fulfill({ status: 201, contentType: 'application/json', body: JSON.stringify({ data: { reported: true } }) });
    });
    await conversation.route('**/api/v1/blocks/student-2', async route => {
      assert.equal(route.request().method(), 'PUT');
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { blocked: true } }) });
    });
    await conversation.goto(`${baseURL}/messages/conversation-1`);
    await conversation.getByText('Use the transit fixture branch.').waitFor();
    await conversation.getByLabel('Write a message').fill('The map is ready for review.');
    await conversation.getByRole('button', { name: 'Send message' }).click();
    await conversation.getByText('The map is ready for review.').waitFor();
    await conversation.getByText('Report message').click();
    await conversation.getByRole('button', { name: 'Submit report' }).click();
    await conversation.getByRole('status').getByText('Report received.').waitFor();
    await conversation.getByRole('button', { name: 'Block Sam Student' }).click();
    await conversation.getByRole('status').getByText('This account is blocked.').waitFor();
    assert(await conversation.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), 'conversation overflowed on mobile');
    await conversation.setViewportSize({ width: 320, height: 700 });
    const conversationOverflow = await conversation.evaluate(() => ({
      scrollWidth: document.documentElement.scrollWidth,
      viewportWidth: window.innerWidth,
      offenders: [...document.querySelectorAll('body *')]
        .filter(element => element.getBoundingClientRect().width > 0 && element.getBoundingClientRect().right > window.innerWidth + 1)
        .slice(0, 8)
        .map(element => ({ tag: element.tagName, className: element.className, text: element.textContent?.trim().slice(0, 60), right: Math.round(element.getBoundingClientRect().right) })),
    }));
    assert(conversationOverflow.scrollWidth <= conversationOverflow.viewportWidth, `conversation overflowed at 320 px: ${JSON.stringify(conversationOverflow)}`);
    conversationAvailable = false;
    await conversation.evaluate(() => window.dispatchEvent(new Event('focus')));
    await conversation.getByRole('alert').getByText('Conversation access changed.').waitFor();
    assert.equal(await conversation.getByText('Use the transit fixture branch.').count(), 0, 'message body should clear after access is withdrawn');
    await conversation.close();
    console.log('Phase 5C grouped discovery, WACP summary, message inbox, campus feed, scoped messages, report/block controls, access revalidation, and 320 px reflow passed');
    if (process.env.PHASE5C_ONLY) return;

    const signup = await browser.newPage({ viewport: { width: 390, height: 844 } });
    await signup.goto(`${baseURL}/signup`);
    await signup.getByRole('heading', { name: 'Start with GitHub' }).waitFor();
    await signup.getByRole('link', { name: /Continue with GitHub/ }).waitFor();
    await signup.getByRole('navigation', { name: 'Account' }).getByRole('link', { name: 'Sign in' }).waitFor();
    await signup.goto(`${baseURL}/login`);
    await signup.getByRole('heading', { name: 'Log in to PeerGit' }).waitFor();
    await signup.close();
    console.log('GitHub signup and login routes passed');

    const accountMenu = await browser.newPage({ viewport: { width: 390, height: 844 } });
    await accountMenu.route('**/api/v1/session', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { authenticated: true, csrf_token: 'menu-csrf', user: { display_name: 'Test Student', account_type: 'campus', campus_status: 'verified', college_id: 'campus-1' } } }) }));
    await accountMenu.route('**/api/v1/projects**', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { items: [] } }) }));
    await accountMenu.goto(baseURL);
    assert.equal(await accountMenu.getByRole('button', { name: /Create project/i }).count(), 0, 'homepage must not expose repository-free project creation');
    assert.equal(await accountMenu.locator('input').count(), 0, 'homepage should hide project search when zero public projects exist');
    await accountMenu.getByRole('link', { name: 'Add your project' }).waitFor();
    const menuSummary = accountMenu.locator('.account-menu summary');
    await menuSummary.click();
    for (const label of ['Profile', 'My projects', 'GitHub connection', 'Account settings']) {
      await accountMenu.locator('.account-menu').getByRole('link', { name: label, exact: true }).waitFor();
    }
    await accountMenu.keyboard.press('Escape');
    assert.equal(await accountMenu.locator('.account-menu').evaluate(element => element.open), false, 'Escape closes the account menu');
    assert.equal(await accountMenu.evaluate(() => document.activeElement.matches('.account-menu summary')), true, 'Escape returns focus to the menu button');
    await accountMenu.route('**/api/v1/me/github/repositories', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { items: [{ id: 41003, installation_id: 'local-install-1', full_name: 'test-owner/fixture', description: 'Synthetic repository', visibility: 'private', default_branch: 'main', topics: [], expires_at: new Date(Date.now()+60000).toISOString() }], expired_count: 0 } }) }));
    await accountMenu.route('**/api/v1/me/github/installations', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { items: [{ id: 'local-install-1', installation_id: '41001', account: 'test-owner', target_type: 'User', status: 'active', confirmed_at: new Date().toISOString() }] } }) }));
    let retainedProjects = [];
    await accountMenu.route('**/api/v1/me/github/retained-projects', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { items: retainedProjects } }) }));
    await accountMenu.route('**/api/v1/me/github/installations/local-install-1/refresh', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { authorization_url: `${providerOrigin}/repository-authorize` } }) }));
    await accountMenu.route('**/api/v1/me/github/installations/local-install-1/imports', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { items: [{title:'Imported fixture'}] } }) }));
    await accountMenu.route('**/api/v1/me/github/installations/local-install-1/revoke', route => {
      const deleteAfter = new Date(Date.now() + 30 * 86400000).toISOString();
      retainedProjects = [{ id: 'imported-fixture', title: 'Imported fixture', delete_after: deleteAfter }];
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { retained_projects: ['imported-fixture'], delete_after: deleteAfter } }) });
    });
    await accountMenu.route('**/api/v1/projects/imported-fixture/github/restore', route => {
      assert.equal(route.request().method(), 'POST');
      retainedProjects = [];
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { id: 'imported-fixture', visibility: 'private' } }) });
    });
    await accountMenu.route('**/api/v1/projects/import/github', async route => {
      assert.equal(route.request().postDataJSON().repository_id, 41003);
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { authorization_url: `${providerOrigin}/repository-authorize` } }) });
    });
    await accountMenu.goto(`${baseURL}/account/github`);
    await accountMenu.getByRole('heading', { name: 'Import a project from GitHub' }).waitFor();
    await accountMenu.getByText('test-owner/fixture').waitFor();
    assert.equal(await accountMenu.getByRole('button', { name: 'Connect GitHub repository App' }).count(), 0, 'connected installation should not show a duplicate connect action');
    await accountMenu.getByRole('link', { name: 'Manage repository access on GitHub' }).waitFor();
    await accountMenu.getByRole('button', { name: 'Refresh repositories' }).click();
    await accountMenu.waitForURL(`${providerOrigin}/repository-authorize`);
    await accountMenu.goto(`${baseURL}/account/github`);
    await accountMenu.getByText('test-owner/fixture').waitFor();
    await accountMenu.getByRole('button', { name: 'Add to My Projects' }).click();
    await accountMenu.waitForURL(`${providerOrigin}/repository-authorize`);
    await accountMenu.goto(`${baseURL}/account/github`);
    let revokePrompt='';
    accountMenu.on('dialog', async dialog => { revokePrompt=dialog.message(); await dialog.accept(); });
    await accountMenu.getByRole('button', { name: 'Revoke PeerGit connection' }).click();
    await accountMenu.getByText('Connection revoked. Its imports are hidden').waitFor();
    assert.match(revokePrompt,/recoverable for 30 days/);
    assert.match(revokePrompt,/Imported fixture/);
    await accountMenu.getByRole('button', { name: 'Restore privately' }).click();
    await accountMenu.getByText('Imported fixture restored privately.').waitFor();
    await accountMenu.close();
    console.log('Discovery-only homepage, accessible account menu, and private GitHub import initiation passed');

    const staffAccount = await browser.newPage({ viewport: { width: 390, height: 844 } });
    let studentProfileRequests = 0;
    await staffAccount.route('**/api/v1/session', route => route.fulfill({ json: { data: {
      authenticated: true,
      portal: 'student',
      origins: { student: 'http://student.test', faculty: 'http://faculty.test', admin: 'http://admin.test' },
      user: { id: 'faculty-user', display_name: 'Faculty Example', account_type: 'faculty', faculty: true, college_name: 'Example College' },
    } } }));
    await staffAccount.route('**/api/v1/faculty/me', route => route.fulfill({ json: { data: { title: 'Lecturer', department: 'Computer Science' } } }));
    await staffAccount.route('**/api/v1/me', route => { studentProfileRequests++; return route.fulfill({ json: { data: {} } }); });
    await staffAccount.goto(`${baseURL}/account/profile`);
    await staffAccount.getByRole('heading', { name: 'Faculty Example' }).waitFor();
    await staffAccount.getByText('Faculty · Example College · Lecturer · Computer Science').waitFor();
    assert.equal(await staffAccount.getByRole('navigation', { name: 'Account navigation' }).count(), 0, 'staff must not receive student account navigation');
    assert.equal(await staffAccount.getByRole('heading', { name: 'Profile', exact: true }).count(), 0, 'staff must not receive the student profile page');
    assert.equal(studentProfileRequests, 0, 'staff account rendering must not request student profile data');
    for (const [name, href] of [
      ['Continue to dashboard', 'http://faculty.test/faculty'],
      ['Switch to student', 'http://student.test/login'],
      ['Switch to administrator', 'http://admin.test/admin/login'],
    ]) assert.equal(await staffAccount.getByRole('link', { name }).getAttribute('href'), href);
    await staffAccount.close();
    console.log('Role-aware account card and student profile isolation passed');

    const profile = await browser.newPage({ viewport: { width: 390, height: 844 } });
    let profileSessionRequests = 0;
    await profile.route('**/api/v1/session', route => {
      profileSessionRequests++;
      return route.fulfill({ json: {
        data: {
          authenticated: true,
          csrf_token: 'profile-csrf',
          user: { id: 'profile-user', display_name: 'Profile Student', college_id: '', campus_status: 'unverified', account_type: 'unverified' },
        },
      } });
    });
    await profile.route('**/api/v1/me', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { id: 'profile-user', email: 'profile@users.noreply.test', display_name: 'Profile Student', college_id: '', account_type: 'unverified', campus_status: 'unverified', profile: {}, skills: [], consents: ['terms', 'privacy'] } }) }));
    await profile.route('**/api/v1/media/intents', async route => {
      assert.equal(route.request().postDataJSON().visibility, 'private', 'unverified profile images stay private');
      await route.fulfill({ status: 201, contentType: 'application/json', body: JSON.stringify({ data: { id: 'profile-intent' } }) });
    });
    await profile.route('**/api/v1/media/intents/profile-intent/content', async route => {
      assert.match(route.request().headers()['content-type'] ?? '', /^multipart\/form-data;/);
      await route.fulfill({ status: 201, contentType: 'application/json', body: JSON.stringify({ data: { id: 'profile-image' } }) });
    });
    await profile.goto(`${baseURL}/account/profile`);
    await profile.getByRole('heading', { name: 'Profile Student' }).waitFor();
    const initialSessionRequests = profileSessionRequests;
    assert(initialSessionRequests >= 1, 'the account page should load the current session');
    await profile.getByLabel('Profile image (PNG/JPEG, up to 5 MiB)').setInputFiles({ name: 'avatar.png', mimeType: 'image/png', buffer: Buffer.from('synthetic fixture bytes') });
    await profile.getByText('Image uploaded and safely re-encoded. Save your profile to use it.').waitFor();
    await profile.getByRole('link', { name: 'View your uploaded image' }).waitFor();
    assert(await profile.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), 'profile image flow overflowed on mobile');
    await profile.reload();
    await profile.getByRole('heading', { name: 'Profile Student' }).waitFor();
    assert(profileSessionRequests > initialSessionRequests, 'a new page load should fetch the current session');
    await profile.close();
    console.log('Unverified profile image upload path passed at mobile width');

    const portfolio = await browser.newPage({ viewport: { width: 320, height: 780 } });
    const portfolioItem = {
      project_id: 'portfolio-project',
      caption: 'Built the accessible project dashboard.',
      title: 'Campus dashboard',
      summary: 'A synthetic portfolio project.',
      visibility: 'public',
      lifecycle: 'active',
      role: 'owner',
      source_active: true,
    };
    let portfolioShares = [];
    await portfolio.route('**/api/v1/session', route => route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({
        data: {
          authenticated: true,
          csrf_token: 'portfolio-csrf',
          user: { id: 'portfolio-user', display_name: 'Portfolio Student' },
        },
      }),
    }));
    await portfolio.route('**/api/v1/me/portfolio', route => route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({
        data: {
          handle: 'portfolio-student',
          consented: true,
          items: [portfolioItem],
          shares: portfolioShares,
        },
      }),
    }));
    await portfolio.route('**/api/v1/projects', route => route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({
        data: {
          items: [{
            id: 'portfolio-project',
            title: 'Campus dashboard',
            summary: 'A synthetic portfolio project.',
            visibility: 'public',
            lifecycle: 'active',
          }],
        },
      }),
    }));
    await portfolio.route('**/api/v1/me/portfolio/items', async route => {
      assert.equal(route.request().method(), 'PUT');
      assert.deepEqual(route.request().postDataJSON().items, [
        { project_id: 'portfolio-project', caption: 'Built the accessible project dashboard.' },
      ]);
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: {} }) });
    });
    await portfolio.route('**/api/v1/me/portfolio/shares', async route => {
      if (route.request().method() === 'POST') {
        assert.equal(route.request().postDataJSON().audience, 'public');
        portfolioShares = [{ id: 'share-1', audience: 'public', expires_at: '2026-12-27T00:00:00Z', revoked_at: null }];
        await route.fulfill({ status: 201, contentType: 'application/json', body: JSON.stringify({ data: { id: 'share-1', url: '/portfolio/share/opaque-token' } }) });
        return;
      }
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: {} }) });
    });
    await portfolio.route('**/api/v1/me/portfolio/shares/share-1', async route => {
      assert.equal(route.request().method(), 'DELETE');
      portfolioShares = [{ ...portfolioShares[0], revoked_at: '2026-11-27T00:00:00Z' }];
      await route.fulfill({ status: 204, body: '' });
    });
    await portfolio.goto(`${baseURL}/account/portfolio`);
    await portfolio.getByRole('heading', { name: 'Portfolio' }).waitFor();
    await portfolio.getByRole('button', { name: 'Save selections' }).click();
    await portfolio.getByText('Portfolio selections saved.').waitFor();
    await portfolio.getByRole('button', { name: 'Create link' }).click();
    await portfolio.getByLabel('Copy your new link').waitFor();
    await portfolio.getByRole('button', { name: 'Revoke' }).click();
    await portfolio.getByText('Revoked', { exact: true }).waitFor();
    assert(await portfolio.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), 'portfolio editor overflowed at 320 px');
    await portfolio.close();

    const publicPortfolio = await browser.newPage({ viewport: { width: 390, height: 844 } });
    await publicPortfolio.addInitScript(() => {
      window.print = () => { document.documentElement.dataset.printCalled = 'true'; };
    });
    let portfolioVisible = true;
    await publicPortfolio.route('**/api/v1/portfolio/portfolio-student', route => route.fulfill({
      status: portfolioVisible ? 200 : 404,
      contentType: 'application/json',
      body: JSON.stringify(portfolioVisible
        ? { data: { handle: 'portfolio-student', display_name: 'Portfolio Student', headline: 'Computer science student', bio: '', audience: 'public', items: [{ project_id: 'portfolio-project', title: 'Campus dashboard', summary: 'A synthetic portfolio project.', caption: 'Built the accessible project dashboard.', role: 'owner' }] } }
        : { error: { message: 'Portfolio unavailable' } }),
    }));
    await publicPortfolio.goto(`${baseURL}/u/portfolio-student`);
    await publicPortfolio.getByRole('heading', { name: 'Portfolio Student' }).waitFor();
    await publicPortfolio.getByRole('button', { name: 'Print or save as PDF' }).click();
    assert.equal(await publicPortfolio.locator('html').getAttribute('data-print-called'), 'true');
    await publicPortfolio.emulateMedia({ media: 'print' });
    assert.equal(await publicPortfolio.getByRole('button', { name: 'Print or save as PDF' }).count(), 0, 'print control must be hidden in print media');
    await publicPortfolio.emulateMedia({ media: 'screen' });
    assert(await publicPortfolio.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), 'public portfolio overflowed on mobile');
    portfolioVisible = false;
    await publicPortfolio.reload();
    await publicPortfolio.getByRole('heading', { name: 'Portfolio unavailable' }).waitFor();
    await publicPortfolio.close();

    const succession = await browser.newPage({ viewport: { width: 390, height: 844 } });
    const incomingHandover = {
      id: 'handover-1',
      resource_type: 'project',
      resource_id: 'portfolio-project',
      title: 'Campus dashboard',
      from_user_id: 'current-owner',
      to_user_id: 'portfolio-user',
      state: 'pending',
      provider_state: 'upstream_unchanged',
      message: 'Please keep this project moving.',
      expires_at: '2026-12-04T00:00:00Z',
      recipient: true,
    };
    let successionListRequested = false;
    await succession.route('**/api/v1/session', route => route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ data: { authenticated: true, csrf_token: 'succession-csrf', user: { id: 'portfolio-user', display_name: 'Portfolio Student', college_id: 'campus-1' } } }),
    }));
    await succession.route('**/api/v1/me/handoverable', route => route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ data: { items: [] } }),
    }));
    await succession.route('**/api/v1/me/handovers**', route => {
      successionListRequested = true;
      return route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ data: { items: [incomingHandover] } }),
      });
    });
    await succession.route('**/api/v1/handovers/handover-1/accept', async route => {
      assert.equal(route.request().method(), 'POST');
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { state: 'accepted' } }) });
    });
    const successionErrors = [];
    succession.on('pageerror', error => successionErrors.push(error.message));
    const successionResponse = await succession.goto(`${baseURL}/account/succession`);
    try {
      await succession.getByRole('heading', { name: 'Project succession' }).waitFor({ timeout: 10000 });
    } catch (error) {
      const pageText = (await succession.locator('body').innerText()).replace(/\s+/g, ' ').slice(-1000);
      throw new Error(`Succession page did not render (HTTP ${successionResponse?.status()}; URL: ${succession.url()}; page errors: ${successionErrors.join(' | ')}; page: ${pageText}). ${error.message}`);
    }
    await succession.getByText('Please keep this project moving.').waitFor();
    assert(successionListRequested, 'handover request fixture was not used');
    await succession.getByRole('button', { name: 'Accept' }).click();
    await succession.getByText('Ownership transferred in PeerGit.').waitFor();
    assert(await succession.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), 'succession page overflowed on mobile');
    await succession.close();
    console.log('Portfolio consent-aware preview/print/revocation and succession acceptance passed');

    const projectPage = await browser.newPage({ viewport: { width: 1280, height: 900 } });
    projectPage.on('pageerror', error => console.error(`Project detail browser error: ${error.message}`));
    projectPage.on('console', message => { if (message.type() === 'error') console.error(`Project detail console error: ${message.text()}`); });
    await projectPage.route('**/api/v1/session', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { authenticated: true, csrf_token: 'project-csrf', user: { display_name: 'Test Owner', college_id: 'campus-1', terms_accepted: true, privacy_accepted: true } } }) }));
    await projectPage.route('**/api/v1/projects/imported-project/repository', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { repository: { id: 'binding-1', full_name: 'test-owner/imported-project', html_url: 'https://github.com/test-owner/imported-project', description: 'Synthetic repo', default_branch: 'main', topics: [], languages: {}, readme_markdown: '', access_state: 'active', sync_health: 'current', limitations: 'LFS and submodule contents are not rendered in file views.' }, contributions: [{id:'commit-1',kind:'commit',canonical_id:'git:sha1:0123456789abcdef0123456789abcdef01234567',title:'Initial commit',summary:'Initial commit',author_name:'Test Owner',author_login:'test-owner'}, {id:'issue-19',kind:'issue',number:19,state:'open',title:'Example issue',summary:'Synchronized issue detail'}, {id:'pr-14',kind:'pull_request',number:14,state:'open',title:'Example pull request',summary:'Synchronized pull request detail'}] } }) }));
    await projectPage.route('**/api/v1/projects/imported-project/repository/branches', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { default_branch:'main',items:[{name:'main',commit:{sha:'0123456789abcdef0123456789abcdef01234567'}}] } }) }));
    const fixtureSHA = '0123456789abcdef0123456789abcdef01234567';
    let treeRateLimited = true;
    await projectPage.route('**/api/v1/projects/imported-project/repository/tree**', route => {
      if (treeRateLimited) {
        treeRateLimited = false;
        return route.fulfill({ status: 429, contentType: 'application/json', body: JSON.stringify({ error: { message: 'GitHub rate limit reached' } }) });
      }
      const query = new URL(route.request().url()).searchParams;
      assert.equal(query.get('sha') || query.get('ref'), query.has('sha') ? fixtureSHA : 'main');
      return route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { ref:'main',sha:fixtureSHA,tree:[{path:'README.md',type:'blob',size:5,sha:fixtureSHA}] } }) });
    });
    await projectPage.route('**/api/v1/projects/imported-project/repository/history**', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { items: [{ sha: fixtureSHA, commit: { message: 'Initial commit', author: { name: 'Test Owner', date: '2026-11-25T12:00:00Z' } } }] } }) }));
    await projectPage.route('**/api/v1/projects/imported-project/repository/file**', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { path:'README.md',ref:'0123456789abcdef0123456789abcdef01234567',content:'# Hi' } }) }));
    await projectPage.route('**/api/v1/projects/imported-project/repository/commit**', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { sha:'0123456789abcdef0123456789abcdef01234567',files:[{filename:'README.md',status:'modified',patch:'+hello'}] } }) }));
    await projectPage.route('**/api/v1/projects/imported-project/applications', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { items: [] } }) }));
    const mockProject = { id: 'imported-project', title: 'Imported project', summary: 'Original summary', visibility: 'private', lifecycle: 'draft', project_type: 'open_source', recruiting: false, skills: [], version: 1 };
    let projectAccess = true;
    await projectPage.route('**/api/v1/projects/imported-project', async route => {
      if (!projectAccess) {
        await route.fulfill({ status: 404, contentType: 'application/json', body: JSON.stringify({ error: { message: 'Project unavailable' } }) });
        return;
      }
      if (route.request().method() === 'PATCH') {
        const body = route.request().postDataJSON();
        assert.equal(body.summary, 'Updated summary');
        Object.assign(mockProject, { summary: body.summary, visibility: body.visibility, lifecycle: body.lifecycle, version: mockProject.version + 1 });
        await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { id: mockProject.id, version: mockProject.version } }) });
      } else {
        await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { project: { ...mockProject }, description: 'Original description', viewer_role: 'owner', members: [{ user_id: 'owner-1', display_name: 'Test Owner', role: 'owner' }] } }) });
      }
    });
    await projectPage.route('**/api/v1/projects/imported-project/roles', async route => {
      if (route.request().method() === 'POST') {
        assert.equal(route.request().postDataJSON().title, 'Rust contributor');
        await route.fulfill({ status: 201, contentType: 'application/json', body: JSON.stringify({ data: { id: 'role-1', status: 'open' } }) });
      } else {
        await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { items: [] } }) });
      }
    });
    const projectResponse = await projectPage.goto(`${baseURL}/projects/imported-project`);
    try { await projectPage.getByRole('heading', { name: 'Imported project' }).waitFor({ timeout: 5000 }); }
    catch { throw new Error(`Imported project page did not render (HTTP ${projectResponse?.status()}): ${await projectPage.locator('body').innerText()}`); }
    assert.equal(await projectPage.getByRole('link', { name: 'Snapshots', exact: true }).count(), 0, 'ordinary GitHub projects must not expose a snapshots tab');
    await projectPage.getByRole('alert').filter({ hasText: 'GitHub rate limit reached' }).waitFor();
    await projectPage.getByRole('button', { name: 'Retry' }).click();
    await projectPage.getByRole('button', { name: 'README.md' }).click();
    await projectPage.getByText('# Hi').waitFor();
    assert.equal(new URL(projectPage.url()).searchParams.get('path'), 'README.md');
    await projectPage.goBack();
    await projectPage.getByRole('button', { name: 'README.md' }).waitFor();
    await projectPage.goForward();
    await projectPage.getByText('# Hi').waitFor();
    await projectPage.getByRole('link', { name: 'Activity' }).click();
    await projectPage.getByRole('button', { name: 'Initial commit' }).click();
    await projectPage.getByText('+hello').waitFor();
    assert.equal(new URL(projectPage.url()).searchParams.get('commit'), '0123456789abcdef0123456789abcdef01234567');
    await projectPage.getByRole('link', { name: 'Observed issues' }).click();
    await projectPage.getByRole('link', { name: /Example issue/ }).click();
    await projectPage.getByText('Synchronized issue detail').waitFor();
    assert.equal(new URL(projectPage.url()).searchParams.get('item'), 'issue-19');
    await projectPage.getByRole('link', { name: 'Pull requests', exact: true }).click();
    await projectPage.getByRole('link', { name: /Example pull request/ }).click();
    await projectPage.getByText('Synchronized pull request detail').waitFor();
    await projectPage.getByRole('link', { name: 'Settings' }).click();
    await projectPage.getByRole('textbox', { name: 'Summary' }).fill('Updated summary');
    await projectPage.getByRole('button', { name: 'Save details' }).click();
    await projectPage.getByText('Project details saved.').waitFor();
    await projectPage.getByRole('button', { name: 'Share with campus' }).click();
    await projectPage.getByText(/Project published to your campus/).waitFor();
    await projectPage.getByRole('button', { name: 'Make private' }).click();
    await projectPage.getByText('Project made private.').waitFor();
    await projectPage.getByRole('link', { name: 'Open roles' }).click();
    await projectPage.getByRole('textbox', { name: 'Role title' }).fill('Rust contributor');
    await projectPage.getByRole('textbox', { name: 'What will the member work on?' }).fill('Improve the project documentation.');
    await projectPage.getByRole('button', { name: 'Create opening' }).click();
    await projectPage.getByText('Team opening created.').waitFor();
    await projectPage.goto(`${baseURL}/projects/imported-project?tab=code&ref=old-ref&sha=${fixtureSHA}&path=README.md`);
    await projectPage.getByText('# Hi').waitFor();
    await projectPage.getByText('Pinned revision', { exact: false }).waitFor();
    projectAccess = false;
    await projectPage.evaluate(() => window.dispatchEvent(new PageTransitionEvent('pageshow', { persisted: true })));
    await projectPage.getByRole('alert').filter({ hasText: 'Project unavailable' }).waitFor();
    assert.equal(await projectPage.getByText('# Hi').count(), 0);
    await projectPage.close();
    console.log('Repository refresh, project code/activity tabs, publication reversal, and recruiting controls passed');

    const team = { members: [{ user_id: 'owner', display_name: 'Test Owner', role: 'owner' }], applications: [] };
    const teamProject = { id: 'team-project', title: 'Campus robotics', summary: 'Build a campus robot', visibility: 'campus', lifecycle: 'active', project_type: 'open_source', recruiting: true, skills: [], version: 1 };
    const teamRole = { id: 'team-role', title: 'Prototype builder', description: 'Build and test the sensor module.', openings: 1, status: 'open', version: 1, difficulty: 'beginner', good_first_task: true };
    const mountStudent = async (name, userID, owner) => {
      const page = await browser.newPage({ viewport: { width: 390, height: 844 } });
      await page.route('**/api/v1/session', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { authenticated: true, csrf_token: `${userID}-csrf`, user: { id: userID, display_name: name, college_id: 'campus-1', campus_status: 'verified', terms_accepted: true, privacy_accepted: true } } }) }));
      await page.route('**/api/v1/projects/team-project', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { project: teamProject, description: '', viewer_role: owner ? 'owner' : (team.members.some(member => member.user_id === userID) ? 'member' : ''), members: team.members } }) }));
      await page.route('**/api/v1/projects/team-project/roles', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { items: [teamRole] } }) }));
      await page.route('**/api/v1/projects/team-project/applications', async route => {
        if (route.request().method() === 'POST') {
          team.applications.push({ id: 'team-application', role_id: teamRole.id, applicant_name: name, message: route.request().postDataJSON().message, status: 'pending', version: 1 });
          await route.fulfill({ status: 201, contentType: 'application/json', body: JSON.stringify({ data: { id: 'team-application' } }) });
        } else {
          await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { items: owner ? team.applications : [] } }) });
        }
      });
      await page.route('**/api/v1/projects/team-project/applications/team-application/decision', async route => {
        assert.equal(route.request().postDataJSON().decision, 'accepted');
        team.applications[0].status = 'accepted';
        team.members.push({ user_id: 'applicant', display_name: 'Test Applicant', role: 'member' });
        await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { status: 'accepted' } }) });
      });
      await page.goto(`${baseURL}/projects/team-project?tab=open-roles`);
      await page.getByRole('heading', { name: 'Campus robotics' }).waitFor();
      assert(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), `${name} project page overflowed on mobile`);
      return page;
    };
    const applicant = await mountStudent('Test Applicant', 'applicant', false);
    await applicant.getByRole('textbox', { name: 'Why are you interested?' }).fill('I can build and test the sensor module.');
    await applicant.getByRole('button', { name: 'Apply' }).click();
    await applicant.getByText('Application sent.').waitFor();
    const owner = await mountStudent('Test Owner', 'owner', true);
    await owner.getByRole('heading', { name: 'Test Applicant · pending' }).waitFor();
    await owner.getByRole('button', { name: 'Accept' }).click();
    await owner.getByText('Application accepted.').waitFor();
    await applicant.reload();
    await applicant.getByText('Test Applicant · member').waitFor();
    await applicant.close();
    await owner.close();
    console.log('Two-student project application and acceptance passed at mobile width');

    const onboarding = await browser.newPage({ viewport: { width: 390, height: 844 } });
    let confirmationPosts = 0;
    let challengeRequested = false;
    await onboarding.route('**/api/v1/session', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { authenticated: true, csrf_token: 'browser-test-csrf' } }) }));
    await onboarding.route('**/api/v1/me', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { id: 'browser-test-user', college_id: '', email: 'student@users.noreply.test', display_name: 'Browser Test Student', account_type: 'unverified', profile: {}, skills: [], consents: ['terms', 'privacy'], campus_admin: false, mfa_enabled: false } }) }));
    await onboarding.route('**/api/v1/me/onboarding', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { account_type: 'unverified', campus_id: '', campus_verified: false, ...(challengeRequested ? { pending_challenge: { challenge_id: 'browser-test-challenge', email: 'st***@local.edu', expires_at: new Date(Date.now() + 600_000).toISOString() } } : {}) } }) }));
    await onboarding.route('**/api/v1/me/campus-verification/challenges', async route => {
      assert.equal(route.request().postDataJSON().campus_email, 'student-a1b2c3@local.edu');
      challengeRequested = true;
      await route.fulfill({ status: 201, contentType: 'application/json', body: JSON.stringify({ data: { challenge_id: 'browser-test-challenge' } }) });
    });
    await onboarding.route('**/api/v1/me/campus-verification/confirm', async route => {
      confirmationPosts++;
      const body = route.request().postDataJSON();
      assert.equal(body.method, 'otp');
      assert.equal(body.challenge_id, 'browser-test-challenge');
      assert.equal(body.otp, '123456');
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: { verified: true } }) });
    });
    await onboarding.goto(`${baseURL}/onboarding`);
    await onboarding.getByRole('heading', { name: 'Verify your campus email' }).waitFor();
    await onboarding.getByRole('textbox', { name: 'Campus email', exact: true }).fill('student-a1b2c3@local.edu');
    await onboarding.getByRole('button', { name: 'Send verification email' }).click();
    await onboarding.getByRole('status').getByText('A verification link and six-digit code were sent. Check your campus inbox.').waitFor();
    await onboarding.getByRole('link', { name: 'Enter its code' }).click();
    await onboarding.getByLabel('Six-digit code').fill('123456');
    assert.equal(confirmationPosts, 0, 'rendering the confirmation page must not consume the challenge');
    await onboarding.getByRole('button', { name: 'Confirm campus email' }).click();
    try {
      await onboarding.getByRole('status').getByText('Campus email verified.').waitFor({ timeout: 10000 });
    } catch (error) {
      const pageText = (await onboarding.locator('body').innerText()).replace(/\s+/g, ' ').slice(-1200);
      throw new Error(`OTP confirmation did not reach its success state (confirm POSTs: ${confirmationPosts}; URL: ${onboarding.url()}; page: ${pageText}). ${error.message}`);
    }
    assert.equal(confirmationPosts, 1);
    await onboarding.close();
    console.log('Campus onboarding and explicit OTP confirmation routes passed');

    const live = await browser.newPage({ viewport: { width: 390, height: 844 } });
    const liveCampusEmail = `student-${randomBytes(3).toString('hex')}@local.edu`;
    await live.goto(`${baseURL}/signup`);
    await live.getByRole('link', { name: /Continue with GitHub/ }).click();
    await live.getByRole('heading', { name: 'Set up your PeerGit account' }).waitFor();
    await live.getByRole('heading', { name: /Test Student/ }).waitFor();
    assert.equal(await live.locator('.account-panel [role="alert"]').count(), 0, 'a new account with no skills should load without a profile error');
    await live.locator('input[type="checkbox"]').nth(0).check();
    await live.locator('input[type="checkbox"]').nth(1).check();
    await live.getByRole('button', { name: 'Save profile' }).click();
    await live.getByText('Your profile and consent choices are saved.').waitFor();
    const admin = await setupCollegeAdmin(browser, baseURL);
    await live.getByRole('textbox', { name: 'Campus email', exact: true }).fill(liveCampusEmail);
    await live.getByRole('button', { name: 'Send verification email' }).click();
    await live.getByRole('status').getByText('A message was sent to st***@local.edu').waitFor();
    let emailText = '';
    const deadline = Date.now() + 20_000;
    while (Date.now() < deadline) {
      const mail = await fetch(`http://127.0.0.1:8025/view/latest.txt?query=${encodeURIComponent(`to:${liveCampusEmail}`)}`);
      if (mail.ok) {
        emailText = await mail.text();
        if (emailText.includes('six-digit code')) break;
      }
      await new Promise(resolve => setTimeout(resolve, 500));
    }
    const verificationLink = /https?:\/\/[^\s<>]+\/onboarding\/verify#token=[A-Za-z0-9_-]+/.exec(emailText)?.[0];
    assert(verificationLink, 'Mailpit did not capture the verification message from the API worker');
    let confirmPosts = 0;
    live.on('request', request => { if (request.method() === 'POST' && request.url().includes('/api/v1/me/campus-verification/confirm')) confirmPosts++; });
    await live.goto(verificationLink);
    await live.getByRole('heading', { name: 'Check your campus email' }).waitFor();
    assert(!live.url().includes('token='), 'verification token should be removed from the browser URL');
    await new Promise(resolve => setTimeout(resolve, 250));
    assert.equal(confirmPosts, 0, 'opening an email link must not consume the challenge');
    await live.getByRole('button', { name: 'Confirm campus email' }).click();
    await live.getByText('Campus email verified.').waitFor();
    await live.goto(`${baseURL}/onboarding`);
    await live.getByRole('heading', { name: 'Campus verified' }).waitFor();
    repositoryOwner = [...identities.values()].at(-1);
    await runPhase8A(browser, baseURL, live, admin);
    await runCampusTesting(browser, baseURL, live);
    await live.close();
    console.log('Fake GitHub OAuth, worker, Mailpit, link confirmation, and session refresh passed');
  } finally {
    await browser.close();
    await new Promise(resolve => provider.close(resolve));
  }
})().catch(error => { console.error(error); process.exitCode = 1; });
