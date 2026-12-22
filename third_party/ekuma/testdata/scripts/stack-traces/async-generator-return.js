// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

/*---
description: "Reading then while returning from yield shows the async generator frame"
flags: [async]
---*/

async function* generate() {
	yield 0;
}

(async () => {
	for (const queued of [true, false]) {
		const it = generate();
		const first = it.next();
		if (!queued) {
			await first;
		}
		let frame;
		await it.return({
			get then() {
				frame = new Error().stack.split("\n")[2];
				return resolve => resolve(1);
			}
		});
		assert.sameValue(frame.includes("at generate "), true, frame);
	}
})().then($DONE, $DONE);
