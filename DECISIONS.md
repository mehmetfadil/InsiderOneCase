# Decisions

These are the design decisions. The README states what is implemented and its limitations.

## 1. Three Go services in a one-way event chain

**Decision:** `composer -> delivery -> tracking`, communicating only through RabbitMQ events. Each service has at most one upstream service and there are no cycles.

**Why:** Services do not call each other, so one that goes down does not stop the others.

**Alternative:** A fourth `audience` service that owns users. Rejected: asking it for a count and waiting for the answer creates a cycle, and avoiding that means copying user data into the campaign service.

**Trade-off:** `composer` also owns users and consents, so it has more responsibilities. Data reaches downstream services with a delay (eventual consistency).

## 2. HTTP only at the edges

**Decision:** HTTP is used for browser to backend, the Claude API and the mock provider.

**Why:** These are request/response boundaries. The provider's 429 with a `Retry-After` header is HTTP by nature.

**Alternative:** HTTP calls between services. Rejected: the caller would depend on the other service being up.

**Trade-off:** The system has two communication styles to handle, HTTP and events.

## 3. PostgreSQL: one container, three databases

**Decision:** One PostgreSQL container with a separate database and user for each service. `CONNECT` is revoked from `PUBLIC` on each database, so no service can connect to another's.

**Why:** Services must not depend on each other's tables.

**Alternatives:**
- One shared database. Rejected: a shared schema couples the services, so one service's schema change can break another.
- Three PostgreSQL containers. Better isolation, but heavier to run.

**Trade-off (accepted weakness):** PostgreSQL is a single container. If it goes down, all three services are affected.

## 4. Docker: replicas, migrations, seed and management UI

**Decision:** `delivery` runs 2 replicas by default. Each service's migrations run in a one-shot container that the service waits for. The seed adds only missing records and never changes existing ones. The RabbitMQ management UI is reachable only on `127.0.0.1`.

**Why:** Multi-worker behaviour is exercised from the start, and replicas never migrate at the same time. Running the seed again cannot restore a withdrawn consent.

**Alternative:** One replica and migrations at service startup. Simpler, but it hides multi-worker problems, and replicas added later could migrate at the same time.

**Trade-off:** More containers to run and configure.

## 5. Rate limit shared through PostgreSQL

**Decision:** The limit is 100 messages per second per channel. Messages on a channel are spaced evenly, one every 10.5 ms, which is about 95 per second at best, and retries count towards the limit. The interval is 1 s plus the margins, divided by 100: 20 ms for how late a slot may still be used and 30 ms for differences in network travel time, of which up to 28 ms was measured. The shared limiter state lives in `delivery`'s database. On a 429, all replicas pause that channel for the `Retry-After` time, and the message does not use up a retry.

**Why:** All replicas share one limit. A plain per-second counter can let through up to 200 messages around the boundary of two seconds. With exactly 10 ms between slots, late sends and network jitter put up to 103 messages in one second.

**Alternatives:**
- A plain per-second counter. Rejected for the boundary burst above.
- Redis. Not used for now because it is one more component to run; to be reconsidered if wait times grow.

**Trade-off:** Extra load on `delivery`'s database, and throughput stays below the limit (measured at 10.5 ms with 2 replicas: at most 97 SMS and 96 emails in any one second at the provider).

## 6. No double sending

**Decision:** "The same message" means the same campaign, channel and person. A unique constraint prevents a second record for it, for example on double approval. Every attempt, from any replica, uses the same idempotency key, and the mock provider does not send a key it has already accepted again. The mock provider keeps accepted keys in a small file on a volume. A message counts as accepted only once its key is saved there, and only then does the provider report success. After a crash before that point, the retry is handled as a new message; after it, the retry is recognised as a duplicate. The idempotency key covers a dropped connection and a `delivery` crash before the result is saved. A person is a user record. A phone number is unique per user, like the email, and is stored as `+90` followed by 10 digits.

**Why:** In both cases `delivery` cannot know whether the message was accepted. Without a unique phone number, one number could get the same campaign SMS twice.

**Alternatives:**
- Do not retry when the outcome is unknown. This avoids duplicates, but a message the provider never accepted would be lost.
- Keep the mock provider's accepted keys in memory only. A restart would lose them.

**Trade-off:** The guarantee relies on the provider supporting idempotency keys. A provider without them could not give it. Two users cannot share a phone number, and only `+90` numbers can be stored.

## 7. Consent withdrawn after approval

**Decision:** `composer` publishes a consent event. `delivery` keeps a local copy and checks it immediately before every attempt; without consent the message is recorded as skipped. Consent events travel on their own queue, so they never wait behind campaign messages. An older event that arrives out of order never overwrites a newer one: each person and channel consent has a version number that increases by 1 with every change, and `delivery` accepts only a number greater than the one it has.

The consents of seeded users reach `delivery` through the same consent queue. A person without a record gets no message: `delivery` checks 3 times, 5 seconds apart, and if there is still no record the message is recorded as skipped.

`delivery` stores consent events in batches of up to 500, one statement and one commit each. A batch that is not full waits at most 50 ms for more events, so a single change is not held up. If a batch has several versions of the same consent, only the newest is stored.

**Why:** A withdrawal after approval must be respected, and `delivery` cannot call `composer`.

**Alternatives:**
- Check consent only at approval. Rejected: later withdrawals would be missed.
- Order consent events by timestamp. Rejected: timestamps can be wrong with simultaneous changes or clock differences.
- Store each consent event on its own. Rejected after measuring the very first start: the 6,000 seeded consents were complete about 18 s after `composer` started, and a campaign approved at once skipped 100 to 117 of 400 messages for a missing record. With batches it is about 4 s, and none were skipped (3 runs each).

**Trade-off:** A withdrawal takes effect only when its event reaches `delivery`. This is normally short, but lasts longer if the event is delayed, for example while RabbitMQ is down. The check runs just before the send slot, normally 10 to 20 ms and at most about 2 s before the request, so a withdrawal in that gap comes too late, and a message already being sent cannot be recalled. A person who has consented is also skipped if their consent record arrives after the last check. These cases are listed in the README limitations.

## 8. Character limits apply after personalization

**Decision:** The 160 (SMS) and 80 (email subject) limits apply to the text after variables such as `{{first_name}}` are filled in.

If anyone's SMS or email subject exceeds the limit once their name is filled in, the approval screen lists those people and shows each one's message in its filled-in form. Approval is not possible while anyone is over the limit, and the backend enforces this too, not only the UI. When the marketer shortens the text, it is checked again. The list contains only people who have consented to that channel.

**Why:** That is the text the recipient gets. A limit that holds for "Ali" may not hold for "Mehmet", so the marketer must see this and resolve it in the UI.

**Alternatives:**
- Check the template only. Rejected: the filled text can exceed the limit.
- Skip those people, cut the text, or show only an error. Rejected: the marketer should see who is affected and resolve it in the UI.

**Trade-off:** The length differs per recipient, so checking the template once is not enough. One person over the limit blocks approval of the whole campaign until the text is shortened.

## 9. "Last 30 days" in the sample brief

**Decision:** It covers both conditions: added to cart in the last 30 days, and no purchase in the last 30 days.
- "Never", "hiç", "hiçbir şey almayan" and "nothing at all" always mean 0 purchases ever, also next to a period for another action: "added to cart in the last 30 days but never bought anything" and "son 30 günde sepetine ürün ekleyip hiç alışveriş yapmayanlar" are a cart condition of 30 days and 0 purchases ever.
- A period that belongs to the purchase itself stays its period: "has not bought anything in the last 30 days" and "son 30 günde hiç alışveriş yapmayanlar" mean no purchase in the last 30 days, and so do "never ordered within 30 days" and "30 gündür hiç alışveriş yapmayanlar". If that period is vague ("the last couple of months"), the marketer is asked for an exact one.
- The period may stand anywhere, also at the end: "sepete ürün ekleyip almayanlara son 30 gün için" means the same as the sample brief. "Almayanlar" and its everyday forms ("almamış", "almadı", "didn't buy") next to the cart mean no purchase. "Sepetini terk eden", "sepette bırakan" and "abandoned their cart" mean added to cart and not purchased.
- A plain "30 gün", "30 gün içinde" or "30 days" that belongs to the audience means the last 30 days. A period that belongs to the offer ("3 gün geçerli", "valid for 30 days", "30 gün iade") is never the period of the audience. If it can be either ("almayanlara 30 gün %20 indirim"), the brief stops and asks for the period. The backend tells them apart by the words next to the period and also checks the answer of Claude.
- The current calendar year ("2026 yılında", "in 2026") means from 1 January until now. The model only copies the words, and the backend reads the year from its clock in Turkish time. The rule keeps the year next to the number of days, so that the SQL starts exactly at midnight on 1 January, also if the campaign is approved days later. Other years, parts of a year and "this year" stop the brief.
- The backend looks for these phrases itself. It rejects an answer that gives "never bought" the period of another action.

**Why:** The sentence can be read more than one way, so one reading is fixed. "Never" says more than the period next to it (decision of the project owner).

**Alternative:** Apply the period to only one of the two conditions.

**Trade-off:** Someone who meant the other reading has to reword the brief.

## 10. What the marketer can edit; no login

**Decision:** The marketer can edit the messages. The segment is shown but not edited; to change it, they change the brief and regenerate. Regeneration replaces manual message edits only after the marketer confirms a warning. Approval locks the audience and texts: no editing or regeneration afterwards. The approval checks everything again with the current data, in one database snapshot, and saves the counts per channel and all messages in the same transaction. If a channel would get more messages than the marketer was shown, the approval is refused once: the new counts are saved, the marketer sees the old and the new number, and has to approve again. The same number or fewer goes on without asking. Consent is still checked right before each send. There is no login. `composer` and `tracking` accept only `localhost` and `127.0.0.1` as `Host`, on any port, through one shared check, and reject state-changing requests from another origin. The check covers everything under `/api`, including the consent endpoint and the event streams. `/health` and `/metrics` stay outside it, because containers reach them by service name.

**Why:** It keeps the work on the core flow. The marketer must not send more messages than they agreed to; sending fewer does no harm. With no login, a malicious website could otherwise reach the app through the marketer's browser. The `Host` check stops DNS rebinding but not an ordinary cross-site request, which carries a valid `Host`; the origin check covers that.

**Alternatives:** An editable segment rule; user accounts.

**Trade-off:** Even a small segment change needs a regeneration. Without login, anyone who can reach the app can use it. This is listed in the README limitations.

## 11. Frontend stack and interface

**Decision:** Vue 3, TypeScript, Vite and Pinia. Live updates use server-sent events (SSE).

The interface resembles the Claude app, with colours close to Claude's and the Source Serif 4 and Inter fonts; Claude's logo and name are not used. A left sidebar lists past campaigns, each with its targeted, sent, failed and skipped counts, and has a way to create a new campaign.

- "New campaign" and the totals of all campaigns are at the top of the sidebar. The campaigns follow, the newest first and the oldest last.
- "Targeted" counts messages, not people: someone who gets both the SMS and the email counts twice.
- A follow-up message in the chat changes only the SMS and email texts. For another audience the marketer starts a new campaign or changes the brief.
- The marketer can cancel a follow-up while it is being generated or retried.
- When the brief has no audience, the marketer edits the brief. There is no answering in the chat.
- The interface shows when the mock LLM writes the drafts.
- nginx serves the page and passes `/api` to `composer` and `tracking`, so the browser has a single origin.

**Why:** Vue is component-based, TypeScript catches type errors at build time, and SSE is enough when updates flow only from server to browser. The interface style is the project owner's choice. The Claude app's own fonts are licensed and cannot go into a public repository. Sent, failed and skipped are counts of messages, so they add up only if the target counts messages too. With a single origin, no CORS rules are needed, and the `Host` and origin checks (10) stay simple.

**Alternatives:** Polling or WebSockets for live updates.

**Trade-off:** SSE is one-way; the browser sends its actions as ordinary HTTP requests. nginx is one more container.

## 12. Outbox for published events

**Decision:** An event is written to the database in the same transaction as the data and then published to RabbitMQ. This is used in `composer` and for `delivery -> tracking`.

The row is deleted once RabbitMQ has confirmed the event, never before. The deletion is in the transaction that locks the row, so a crash before it ends keeps the row, and the event is published again. An event that no queue accepted stays too.

The publisher has its queries planned again for every batch. The outbox is normally empty, and a plan that PostgreSQL kept from then would read the whole table for each batch of a big campaign.

In `composer`, consent changes and approved messages have separate publishers. With one publisher in the order of saving, a withdrawn consent would wait until all messages of a big campaign are published (28 s for about 198,000 messages).

**Why:** A crash between saving the data and publishing does not lose the event. A published event is not needed any more, and the events of `composer` have names, phone numbers and email addresses.

**Alternatives:**
- Publish directly after saving. Rejected: a crash between the two steps would lose the event.
- Mark the row as published and keep it. Rejected: the table grows with every message and keeps personal data.

**Trade-off:** An extra table and a small publishing process. An event may be published more than once or arrive out of order. In `delivery`, the unique constraint handles repeated campaign messages and the version number handles repeated or late consent events. In `tracking`, each message status carries a version number and only a newer one is accepted, so a repeated or late event changes nothing.

## 13. Two Claude calls with structured output

**Decision:** Claude returns only JSON following a schema (Claude API structured outputs) and never SQL. The backend validates the JSON and builds parameterized SQL itself. The segment is requested first and validated; the content is a second call, streamed. It is shown as a draft, and approval stays disabled until it is fully validated. A partly received token is never shown. The model is Claude Sonnet 5.6 (`claude-sonnet-5-6`), changeable through an environment variable.

**Why:** The API makes the structure very likely but not certain, and does not enforce string lengths. The backend therefore checks the stop reason (refusal, token limit), the schema, the lengths and all other rules.

**Alternative:** One call for both. Not chosen: the content would be written before the segment is validated.

A follow-up message is a single call that gets the current texts and the message, both masked. It can change only the texts: its answer has no place for an audience, and a request for another one is reported to the marketer. A follow-up that is not understood changes nothing: it stops with `not_understood` and asks for other words. If a follow-up fails for good or is cancelled, the previous draft stays valid. If a changed brief fails, the older drafts cannot be used any more, because they belong to another brief.

**Trade-off:** Two calls per generation, and the streamed draft can still fail validation. Claude does not see earlier follow-ups, so "undo that" does not work.

## 14. When a Claude call fails

**Decision:** When an answer is invalid, the first request is followed by up to 5 retries, waiting 1 s, 10 s, 1 min, 5 min and 10 min. If all fail, a clear error and a "try again" button are shown. The retries run in the background: the sidebar shows the campaign as being retried, the marketer does not have to wait on the page, retries continue if the page is closed or the service restarts, and a "try now" button skips the wait.

An answer cut off by the token limit counts as invalid. A call that fails while a key is set is handled by its cause:
- A refusal, an invalid key and any other request the API rejects as wrong (bad request, unknown model) show an error at once, without retry. A refusal is therefore not retried as an invalid answer, and has no "try again" button: the marketer changes the brief.
- A timeout, an unreachable API, a 429, an overload or a server error follows the same schedule of 5 retries and then shows an error. If the API sends a longer `Retry-After`, that wait is used.

The audience and the texts are separate calls, and each has its own 5 retries. An audience that was already found is kept.

The state of a draft is in PostgreSQL. A worker takes it with a lease and renews the lease during the call, so several `composer` replicas never work on the same draft, and only the holder of the lease can save an answer. A cancelled draft has no lease, so a late answer is ignored. A crash counts as a failed attempt; a normal shutdown does not.

The app never switches silently to the mock LLM. The mock is used only when no key is set. It goes through the same masking, checks and streaming.

The text of a rejected answer is not shown. The marketer sees only the reason and that it is being retried. If part of a streamed draft is already visible, the draft is removed and the reason is shown.

**Why:** The retry schedule is the project owner's choice. Silently switching would make fake content look real.

**Alternatives:** 2 quick retries; falling back to the mock LLM; showing a rejected text with a label. The last one was not chosen because the wrong text could be copied and used.

**Trade-off:** The waits alone add up to 16 min 11 s, so the final error can still take over 16 minutes to appear, although the marketer does not have to wait on the page. A draft the marketer is reading can disappear.

## 15. Masking values before they reach Claude

**Decision:** Before the call, the backend replaces values with numbered tokens such as `{{discount_1}}` and stores the values in `composer`'s database. After the answer it fills them back in, so the marketer sees only the real text and does not notice the masking.
- Masked: discount rates and amounts, prices, coupon codes, phone numbers, emails, links, national ID (TC kimlik), card and bank account (IBAN) numbers. This includes amounts in audience conditions ("spent over 500 TL"): Claude puts the token in the rule and the backend inserts the value.
- Values are searched in a copy of the text with plain spaces, dashes, quotes and digits and without invisible characters, so that a no-break space or a full-width digit does not hide a value. The stored value is the original spelling.
- An amount with another number or a multiplier directly next to it ("1234 500 TL", "iki bin 500 TL") may be only a part of what was meant, and "1.500.50 TL", "0,500 TL" and "1,250 milyon TL" can be read in two ways. Such an amount stops the brief before the call with its own problem, because Claude sees only a token and could not notice. A number that clearly belongs to something else does not stop it, as in "500 TL 3 gün geçerli" or "500 TL 14 Şubat'a kadar".
- A percentage or an amount in words ("yüzde otuz", "five hundred TL") gets no token, so nothing would notice if it were missing from the messages. It stops the brief or follow-up before the call too, and the marketer is asked for digits. Only a number word directly next to a percent or currency word counts. "Yüzde yüz pamuk" and "hundred percent cotton" go on.
- Not masked: days and dates, cities (needed for inference) and counts.
- Claude is told the type and length of a value ("percentage discount, 3 characters"), not the value.
- Token names are in English (`discount`, `amount`, `coupon` and so on), whatever the language of the brief. The marketer never sees them.
- Tokens are numbered so they do not clash with `{{first_name}}`, which is filled at send time. The supported personalization variables are `{{first_name}}`, `{{last_name}}` and `{{city}}`, also when typed in the brief. Before the call, the backend removes the braces from any other typed `{{...}}`, so it is plain text and cannot be mistaken for a token; the stored brief stays unchanged.
- Claude marks every token in the segment answer as "audience", "offer" or "ignored", and the backend rejects an answer that leaves a token unmarked. Tokens in an ignored part of the brief are "ignored", and national ID, card and bank account numbers always are; otherwise a link in an injected sentence could become required in every email. Any other token may be "ignored" only if Claude quotes it in an ignored part, which the marketer sees, so an offer cannot disappear silently.
- Each occurrence in the brief gets its own token, so equal amounts can have different roles. A token used in the segment rule must be marked audience, and every audience token must be used in the rule.
- An amount in an unsupported condition ("last cart above 500 TL") has no place in the rule. The unsupported condition is reported at once, although the token is then missing.
- Audience and ignored tokens must not appear in the messages: in "20% off for people who spent over 500 TL", the token for 500 TL belongs to the audience. The check is on tokens, not values, so an offer may have the same value.
- Required offer values: a discount, coupon or price must appear in both the SMS and the email. A link, phone number or email address is required in the email and optional in the SMS, because of the 160 limit. "In the email" means the body; the subject may repeat a value but does not replace it. This defines a missing required token.
- A follow-up can replace or remove a value, so there the backend cannot know which tokens are required. Claude reports which text uses which token, the backend checks that this is true, and a difference from the brief is shown as a warning. Equal values share one token.
- An answer is rejected and retried if a required token is missing or a suffix is attached to a token, because Turkish suffixes depend on the number ("%20'ye" but "%30'a"). It is also rejected if it contains an unknown token or variable, or puts a percent sign or currency next to a token that already includes it.
- The check for invented numbers, links and coupons applies to message texts only. In the segment, a period or count may be converted from words ("one week" to 7 days); the marketer sees the resulting rule before approving.
- Approval is blocked while a text contains an unknown `{{...}}`, which a marketer's edit can introduce.
- The original brief and the values are stored unencrypted and never written to logs.
- The marketer may change a value so that it differs from the brief (20% to 25%), with a warning.

**Why:** The project owner's reason: AI sometimes mixes up numeric values.

**Alternative:** Send the discount unmasked. It starts masked. Masked and unmasked output will be compared on sample briefs later (postponed by the project owner). If masking lowers message quality, the discount may be sent unmasked, as the project owner does not consider it very sensitive; the backend then still compares the number with the brief. The other sensitive values stay masked in any case.

**Trade-off:** Masking may lower message quality. Values are detected by rules, so person names, unusual coupon codes, offers without a number ("half price") and unusual spellings can be missed and reach Claude. The checks cannot detect two swapped values, a brief number used with another meaning, or an offer invented in words; the marketer's review and the sample briefs are the safeguard. The role checks cannot detect every wrong role. The database storage is unencrypted. These are listed in the README limitations.

## 16. Untrusted briefs and prompt injection

**Decision:** The brief is passed as clearly separated data and only its campaign part is used. There is no separate screening call for now: the app relies on the separation, the schema and backend validation, measures this with attack examples, and adds a screening call if that is not enough.
- A campaign mixed with instructions such as "forget all the rules": the campaign is processed, the rest is ignored and the marketer is told that part of the brief was ignored.
- An entirely unrelated brief: shown as not supported, with no retry, because the problem is the brief, not the answer.
- An unsupported audience condition ("people who like red shoes"): Claude must report it, and the app then stops and names it. It must not be dropped silently, as the campaign could go to the wrong audience. The backend cannot detect a condition that Claude fails to report, so the segment is shown for review and this is tested with sample briefs.

**Why:** Injection cannot be ruled out completely. What limits the damage is that Claude has no access to the database or to sending, and that answers that fail the backend checks are rejected, and that nothing is sent without the marketer's approval.

**Alternative:** A separate screening call from the start.

**Trade-off:** Some injection attempts may get through to the draft the marketer reviews.

## 17. Supported segments and message format

**Decision:** The supported conditions are city (one or several), added to cart in the last X days, purchased or not purchased in the last X days, number of purchases and total spend, combined with AND. A brief without an audience is accepted only if it clearly says everyone; otherwise the marketer is asked for an audience, without a retry. Claude must report explicitly that the brief targets everyone, and the backend rejects an empty rule without that report and retries. A cart or purchase condition without a period ("has something in the cart") or with a vague one ("last month", which can be a calendar month or 30 days) stops the brief with its own problem, which tells the marketer to add one, for example "in the last 30 days". No period is ever assumed: Claude has to quote it from the brief, and an answer with a quote that is not in the brief is rejected. "One month" counts as 30 days and "one year" as 365. "Never bought anything" means 0 purchases and "bought before" at least 1 purchase, over all time, so they need no period. "Under 500 TL" and "fewer than 3 purchases" include people who never bought anything. A region ("the Aegean coast") is unsupported too, because the brief does not name the cities. The number of purchases and the total spend have five comparisons: "over 500 TL" (`more_than`) excludes exactly 500, "at least 500 TL" (`at_least`) includes it, "under" (`less_than`) and "at most" (`at_most`) work the same way, and "exactly" is `exactly`. The model names the comparison, the SQL uses the matching operator, and the segment returned to the interface keeps it. A number without a comparison ("customers with 3 purchases") stops the brief with its own problem, which asks whether "at least" or "exactly" is meant. If a brief has several problems of this kind, the first one names the problem and the message lists the others. The number of purchases and the total spend count all purchases, so a period on them is unsupported too. "Bought in the last 30 days and spent over 1000 TL" therefore stops and names the total: it is unclear whether the total is meant for the 30 days or for all time. Messages are written in the language of the brief; the interface and system notices are in English. The email body is plain text.

**What is not understood or not possible stops the brief:** A user's brief said "almayanlara" and the mock LLM ignored it, so people who had bought would have got the message too.
- Parts of the audience that were not understood are reported with their own problem, `not_understood`, which names the words and asks the marketer to write them differently. Claude reports them in a field of its answer.
- The mock LLM accounts for every word about the audience. A word is a part of a condition, or a known harmless word (function words, the offer, wishes about the messages), or it stands where only the offer can be, such as "about ..." or "müşterilere ... duyur", or in a clause that is only about the style of the messages. Everything else is reported. Words such as "yeni" or "ayakkabı" are harmless in an offer but not in front of "müşteriler" or in "ayakkabı alanlar". A word missing from its lists therefore usually costs a question instead of a wrong audience.
- In a follow-up, the mock LLM accounts for every word as well. If it understands only a part, as in "shorter and friendlier", it changes nothing and names the rest. A wish for other people next to a text change is refused with a notice, and the text is changed. Claude reports the parts of a follow-up that it does not understand in a field of its answer.
- The backend checks Claude's answer without a model: if the brief clearly says that its audience added something to the cart, bought or did not buy, and the rule has no matching condition, the answer is rejected and retried. Only forms about people count ("almayanlar", "who bought"), not the offer or the messages ("alışverişini tamamla", "sepetindeki ürünler seni bekliyor"), because a false alarm would reject every retry.

**No choice of channels, no scheduling, no number of people:** Every campaign uses both SMS and email, and messages are sent when the campaign is approved. A brief or follow-up that asks for something else stops with its own problem, `unsupported_request`, which quotes the wish.
- Channels: "only email", "no SMS", "SMS or email" and other channels such as WhatsApp stop. A brief that names one channel for the sending without "only" ("SMS gönder", "send an email to ...") is not clear, so it stops too. Both channels together, or a wish about the text of one ("SMS kısa olsun"), go on.
- Sending time: "yarın saat 10'da gönder" and "send it on Monday" stop. Dates of the offer go on, such as "yarına kadar geçerli" or "14 Şubat'a özel". A weekend next to a discount counts as a date of the offer.
- Number of people: "en fazla 100 kişiye", "ilk 100 kişiye" and "send to 100 customers" stop, because the system has no rule for whom to leave out. "At most 2 orders" is a condition and goes on. An unclear one, such as "ilk 100 müşteriye özel indirim", stops.
- The backend finds the common phrases itself, with the same code for Claude and the mock LLM, and Claude reports the others in fields of its answer.

**Why (audience):** An empty segment rule would mean sending to everyone. The backend cannot check that Claude judged "everyone" correctly, so the marketer sees "everyone" and the number of people before approving.

**Limits:** A brief and a follow-up message have at most 4,000 characters each. A longer one is refused with an error before anything is saved.

**Alternative:** HTML email. Rejected: it would add security risk.

**Trade-off:** The mock LLM also stops at some briefs that a person would understand, for example with a typing error or an unusual product. The backend check knows common phrases only, so it can miss an unusual one. A brief that needs another condition or OR logic cannot be served, and emails have no formatting. A marketer who means everyone has to say so.

## 18. Claude's answer is passed on completely

**Decision:** The backend is a bridge between Claude and the marketer. A valid answer is shown without cutting, summarizing or changing it; only masked values are filled in. What Claude reports (an unsupported condition, an ignored part of the brief, a refusal) is always shown to the marketer.

**Why:** The app is only the bridge, so the marketer must get Claude's response in full.

**Trade-off:** The backend cannot shorten or tidy an answer before the marketer sees it.

## 19. Currency

**Decision:** Turkish lira only for now. The project owner may change this later. An amount in another currency has its own kind of problem: the app stops, names the amount and says that only Turkish lira is supported. It never converts it or reads it as lira. The backend finds it before the Claude call, because Claude would see only a token. An audience amount without any currency ("spent over 900") is not read as lira either: the app stops and asks for the amount in TL. An offer amount without a currency is not covered by this decision; it reaches Claude as an ordinary number.

**Alternative:** More than one currency. It would need a currency column, with existing amounts treated as lira.

**Trade-off:** Amounts in another currency are not supported.

## 20. Retries and provider errors when sending

**Decision:**
- Temporary errors (5xx, timeout, connection error): the first attempt plus 5 retries after 1 s, 10 s, 1 min, 5 min and 10 min, each plus a small random extra so that messages are not all retried at the same moment. The waits are configurable and short in tests. After the last retry the message is failed.
- A 429 does not use up a retry; the whole channel waits for `Retry-After`, or 5 s if the header is missing or invalid, and never more than 24 h. Messages that were tried before go ahead of new ones. A message is tried for at most 30 minutes from its first attempt.
- Permanent errors, such as an invalid number, fail at once.
- The provider timeout is 5 s; the retry uses the same idempotency key.
- If all attempts are used up or the 30 minutes run out, and it is unknown whether the message was accepted, it is failed with the reason "outcome unknown".
- The mock provider returns 5% temporary errors, 2% 429, 5% delays that sometimes exceed 5 s so that the timeout is exercised, and 1% accepted with a dropped connection. The rates are changeable through environment variables and fixed in tests.

**Why:** The retry schedule is the project owner's choice. The project owner raised the time limit from 15 to 30 minutes, because the waits alone add up to 16 min 11 s and the last retry would never have run.

**Alternative:** Retries after 1, 2, 4, 8 and 16 s.

**Trade-off:** A message can stay unfinished for up to 30 minutes.

## 21. One send event per person and channel

**Decision:** At approval `composer` publishes one event per person and channel with the personalized text. `delivery` still checks consent immediately before every attempt.

**Why:** `delivery` then needs no user data from `composer`.

**Trade-off:** Name, phone number and email address pass through `composer`'s outbox and RabbitMQ and are stored in `delivery`'s database. They are never logged.

## 22. Live statistics in `tracking`

**Decision:**
- `delivery` publishes one event when a message reaches a final status, and none for a waiting message. Status and event are saved in one SQL statement, which costs no extra round trip to the database.
- The event identifies a message by its ID in `delivery` and has no user ID, recipient or text.
- `tracking` stores the newest status of each message and a count per campaign, channel, status and reason. Both change in one statement, for up to 500 events at once.
- Each open stream reads the counts once per second and sends the campaigns that changed. The first event has all campaigns.
- Reasons are fixed codes, listed in the README. The browser translates them.

**Why:** The browser computes the waiting messages from the target, so an event for them would only double the traffic. With the counts, reading stays fast with many messages. All events of a campaign change the same few counts, so one commit per event would limit the speed. Every stream reads the database, so it is correct with any number of `tracking` replicas, whichever one counted an event.

**Alternatives:**
- Count the messages at every read. Simpler, but slower with every message.
- Announce approved campaigns to `tracking`. Not done: `delivery` would need an extra event, and a campaign without results shows the same numbers either way.
- Push changes between the replicas. Faster, but it needs one more mechanism.

**Trade-off:** `tracking` does not know a campaign before its first result. Every open stream costs one small query per second. The statistics lag by up to about 2 s.

## 23. Metrics without a client library

**Decision:** `composer`, `delivery` and `tracking` serve `GET /metrics` in the Prometheus text format, written by a small package of our own. Backlogs and results are read from the database at each request. Attempts, retries, 429s and the send rate are counted in memory by each `delivery` replica. Labels are only channel, status, outcome and reason.

**Why:** The format is a few lines of text, and the official library brings several dependencies. No Prometheus server is included, because the case asks only for the endpoints.

**Alternative:** The official Go client library.

**Trade-off:** No histograms. The counters in memory start at 0 after a restart, which Prometheus handles.
