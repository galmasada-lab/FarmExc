# WhatsApp line setup (owner steps)

The full step-by-step guide for the owner is kept in Hebrew in the project files (`golive/whatsapp-setup-he.md`). Summary:

1. **Twilio**: buy a UK mobile number (+44 7, about $2.50/month; Regulatory Bundle: business details or a passport, address anywhere). Incoming SMS show under Monitor > Logs > Messaging.
2. **Meta**: Business portfolio, a Business-type app with the WhatsApp product, privacy policy URL https://farmexc.com/data/.
3. **Add the number** in WhatsApp > API Setup, verify by SMS (the code shows in Twilio's logs), set the two-step PIN if asked.
4. **Keys**: phone number ID (API Setup), app secret (App settings > Basic), a permanent system-user token with `whatsapp_business_messaging` and `whatsapp_business_management`; a payment method in WhatsApp Manager (service replies are free up to 1,000 a month per number since 1 Oct 2026, then charged per message); start business verification.
5. **Server**: `sudo farmexc-set-keys`, section F (number, phone number ID, token, app secret). It generates the webhook verify token, runs `farmexcd whatsapp-check` (one read call to Meta, nothing sent) and prints the callback URL `https://farmexc.com/api/v1/farmer/inbound/whatsapp` and the verify token for WhatsApp > Configuration. Subscribe the `messages` field and switch the app to Live.
6. **Test**: message the number from a phone; the assistant answers in the language of the message.

Keep the Twilio number for good: if it lapses, the WhatsApp line goes with it.
