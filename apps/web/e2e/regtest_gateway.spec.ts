import { expect, test } from '@playwright/test';

const TEST_REG_DEST = 'bcrt1qw508d6qejxtdg4y5r3zarvary0c5xw7kygt080';

test('Full non-custodial BTC Gateway Regtest E2E flow', async ({ page, browser }) => {
  const uniqueEmail = `e2e-${Date.now()}@regtest.local`;
  const leakedSecrets: string[] = [];
  let capturedMnemonicWords: string[] = [];

  // Intercept every API call to verify recovery phrase & private keys never leave browser
  page.on('request', (req) => {
    const url = req.url();
    if (!url.includes('/api/v1/') && !url.includes('/v1/')) return;
    const body = req.postData() ?? '';
    if (body.includes('xprv') || body.includes('tprv')) {
      leakedSecrets.push(`xprv/tprv found in ${url}`);
    }
    if (capturedMnemonicWords.length >= 12) {
      const fullPhrase = capturedMnemonicWords.join(' ');
      if (body.includes(fullPhrase)) {
        leakedSecrets.push(`mnemonic found in ${url}`);
      }
    }
  });

  // 1. Login via Google Regtest OAuth
  await page.goto('/login');
  await page.fill('#regtest-email', uniqueEmail);
  await page.fill('#regtest-name', 'E2E Merchant');
  await page.click('button:has-text("Sign In (Regtest Google Identity)")');
  await page.waitForURL('**/onboarding');

  // 2. Onboarding: Generate 12-word BIP39 wallet locally
  await page.click('button:has-text("Create 12-Word Wallet")');
  const gridText = await page.locator('[data-testid="mnemonic-grid"]').innerText();
  // Format is "1. word"
  const wordMatches = [...gridText.matchAll(/\d+\.\s+([a-z]+)/g)].map((m) => m[1]!);
  expect(wordMatches.length).toBe(12);
  capturedMnemonicWords = wordMatches;

  await page.locator('input[type="checkbox"]').check();
  await page.click('button:has-text("Verify Backup Words")');

  // Fill the 3 randomized word prompts
  const verifyInputs = page.locator('input[data-testid^="verify-word-"]');
  const count = await verifyInputs.count();
  expect(count).toBe(3);
  for (let i = 0; i < count; i++) {
    const inp = verifyInputs.nth(i);
    const testId = await inp.getAttribute('data-testid');
    const idx = Number(testId!.replace('verify-word-', ''));
    await inp.fill(capturedMnemonicWords[idx]!);
  }
  await page.click('button:has-text("Confirm Words")');

  // Set local vault encryption password
  await page.fill('#vault-pass', 'GatewayVaultPass99!');
  await page.fill('#vault-pass-confirm', 'GatewayVaultPass99!');
  await page.click('button:has-text("Verify Phantom Compatibility")');

  // Verify Phantom-compatible Mainnet BIP84 & BIP86 addresses
  const p84 = await page.locator('[data-testid="phantom-bip84-addr"]').innerText();
  const p86 = await page.locator('[data-testid="phantom-bip86-addr"]').innerText();
  expect(p84.startsWith('bc1q')).toBe(true);
  expect(p86.startsWith('bc1p')).toBe(true);

  await page.click('button:has-text("Complete Non-Custodial Setup")');
  await page.waitForURL('**/dashboard');

  // 3. Configure Invoice Branding Settings inside /invoices
  await page.goto('/invoices');
  await page.click('button:has-text("Invoice Branding & Settings")');
  await page.locator('input').nth(1).fill('Acme Bitcoin Store');
  await page.click('button:has-text("Save Branding")');
  await expect(page.locator('text=Invoice branding settings saved.')).toBeVisible();
  await page.click('button:has-text("Invoices")');

  // 4. Create API Key & check Developers portal
  await page.goto('/api-keys');
  await page.click('button:has-text("Create API Credentials")');
  await expect(page.locator('[data-testid="revealed-public-key"]')).toBeVisible();
  await expect(page.locator('[data-testid="revealed-secret-key"]')).toBeVisible();
  await page.click('button:has-text("Done")');

  await page.goto('/developers');
  await expect(page.locator('h1:has-text("Developer Portal")')).toBeVisible();

  // 5. Create Invoice & pay via Unauthenticated Hosted Invoice Page (/checkout/inv_...)
  await page.goto('/invoices');
  await page.click('button:has-text("Create Invoice")');
  const checkoutLink = page.locator('a:has-text("Open Invoice")');
  await expect(checkoutLink).toBeVisible();
  const checkoutHref = await checkoutLink.getAttribute('href');
  expect(checkoutHref).toContain('/checkout/inv_');

  const guestCtx = await browser.newContext();
  const guestPage = await guestCtx.newPage();
  const baseUrl = process.env.REGTEST_BASE_URL ?? 'http://localhost:3000';
  await guestPage.goto(`${baseUrl}${checkoutHref}`);
  await expect(guestPage.locator('text=Acme Bitcoin Store')).toBeVisible();
  const depAddr = await guestPage.locator('[data-testid="checkout-deposit-address"]').innerText();
  expect(depAddr.startsWith('bcrt1q')).toBe(true);

  // Trigger real Regtest payment + 1 block confirmation
  await guestPage.click('button:has-text("Pay & Mine 1 Block (Real Regtest Tx)")');
  await expect(guestPage.locator('text=Payment Confirmed')).toBeVisible();
  await guestCtx.close();

  // 6. Verify balance updated on Dashboard and perform Non-Custodial PSBT Withdrawal via Withdraw Popup
  await page.goto('/dashboard');
  await expect(page.locator('[data-testid="total-btc-balance"]')).not.toHaveText('0.00000000 BTC');

  await page.click('button:has-text("Withdraw")');
  await page.fill('#wd-dest', TEST_REG_DEST);
  await page.fill('#wd-amt', '0.00002000');
  await page.click('button:has-text("Prepare Unsigned PSBT")');
  await expect(page.locator('button:has-text("Sign Locally & Broadcast")')).toBeVisible();
  if (await page.locator('#sign-vault-pass').isVisible()) {
    await page.fill('#sign-vault-pass', 'GatewayVaultPass99!');
  }
  await page.click('button:has-text("Sign Locally & Broadcast")');
  await expect(page.locator('text=Withdrawal broadcast!')).toBeVisible();

  // Mine 1 block on Dashboard (wait for /api/v1/regtest/mine response) and verify withdrawal confirmed in popup
  await page.click('button[aria-label="Close"], div.fixed button:has(svg)');
  await page.goto('/dashboard');
  await Promise.all([
    page.waitForResponse((resp) => resp.url().includes('/api/v1/regtest/mine') && resp.status() === 200),
    page.click('button:has-text("Mine 1 Regtest Block")')
  ]);
  await page.click('button:has-text("Withdraw")');
  await expect(page.locator('text=confirmed').first()).toBeVisible();

  expect(leakedSecrets).toEqual([]);
});
