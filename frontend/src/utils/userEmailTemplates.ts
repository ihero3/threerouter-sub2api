import { applySiteBrandingToText } from '@/utils/branding'

// 管理员手动给用户发邮件时随机挑选的欢迎/充值引导正文。
// 每次打开发邮件弹窗随机取一条，用户管理页与用量排行页共用同一份，保证内容统一。
export const WELCOME_EMAIL_TEMPLATES: readonly string[] = [
  `Hey there, welcome to Threerouter! 👋

Glad you're here. If you ever find the free tier a bit limiting, topping up is the easiest fix — your concurrency goes up right away and the usage caps come off, so you can just use it however you like without constantly watching the numbers. And if anything ever comes up, just open a ticket. A real person will get back to you as soon as we see it. We're here to make sure you have a smooth ride.

BR
Threerouter`,
  `Welcome to Threerouter! Really glad to have you with us. 😊

A quick tip: once you top up, your concurrency gets a nice boost and your usage limits are lifted — no more stopping halfway or worrying about quotas. It's the easiest way to actually enjoy the service. And don't hesitate to submit a ticket if you need anything; we read every one and reply as soon as we can. Thanks for being here.

BR
Threerouter`,
  `Hi, and welcome to Threerouter! 🎉

We want you to get the most out of this. If the free limits start feeling tight, a top-up unlocks higher concurrency and removes the usage caps entirely — you'll feel the difference right away. And we're not hard to reach: open a ticket anytime and we'll get back to you once we've seen it. Enjoy the ride!

BR
Threerouter`,
  `Welcome to Threerouter! So happy you're here. 🙌

Here's the thing — a lot of users tell us the free limits slow them down. The fix is simple: top up, and your concurrency goes up while the usage caps disappear, so you can just focus on what you're doing. And if you ever need a hand, just open a ticket. We actually read them and reply as soon as we see them. Thanks for trusting us.

BR
Threerouter`,
  `Hey, welcome aboard Threerouter! 👋

We're glad to have you. If you're enjoying the service and want more room to breathe, topping up is the way to go — higher concurrency, no usage caps, and you can use it as much as you need. And remember, we're always one ticket away. Submit one anytime and we'll reply as soon as we see it. Thanks for being part of this.

BR
Threerouter`,
  `Welcome to Threerouter! Really appreciate you being here. 😊

Want to get the full experience? A top-up raises your concurrency and opens up your usage limits completely — no more hitting walls mid-task. It's a small step that makes a big difference. And if anything comes up, just open a ticket. We'll get back to you as soon as we see it. Enjoy!

BR
Threerouter`,
  `Hi there, welcome to Threerouter! 🎈

We're here to make things easy for you. If the free tier starts holding you back, a quick top-up boosts your concurrency and lifts the usage caps — so you can just use the service without the hassle. And we're always listening: open a ticket whenever you need, and we'll reply as soon as we see it. Thanks for choosing us.

BR
Threerouter`,
  `Welcome to Threerouter! Glad you found us. 🙏

Quick tip from us: topping up is the easiest way to unlock the full experience — your concurrency goes up and the usage limits come off, so you can use it freely and without interruption. And if you ever need help, just submit a ticket. We read every one and reply as soon as we can. Enjoy your time here!

BR
Threerouter`,
  `Hey, welcome to Threerouter! 👋

We want you to really enjoy the service. When you're ready for more, a top-up gives you higher concurrency and removes the usage caps — no more waiting or watching limits. It's worth it. And if anything ever comes up, just open a ticket; we'll get back to you as soon as we see it. Thanks for being with us.

BR
Threerouter`,
  `Welcome to Threerouter! So glad you're here. 😊

Here's a friendly heads-up: if the free limits ever feel tight, topping up is the simplest way to unlock more — higher concurrency, no usage caps, and you can just use it to your heart's content. And we're always here if you need us: open a ticket anytime and we'll reply as soon as we see it. Thanks for trusting Threerouter.

BR
Threerouter`
]

/** 随机取一条欢迎正文，用于发邮件弹窗的默认内容。 */
export function pickRandomWelcomeEmailBody(siteName: string): string {
  const idx = Math.floor(Math.random() * WELCOME_EMAIL_TEMPLATES.length)
  return applySiteBrandingToText(WELCOME_EMAIL_TEMPLATES[idx], siteName)
}
