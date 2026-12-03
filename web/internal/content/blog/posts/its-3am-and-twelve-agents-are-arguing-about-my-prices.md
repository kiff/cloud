---
title: "It's 3 a.m., and twelve agents are arguing about my prices"
kind: "essay"
date: "2026-12-03"
summary: "Six weeks of quiet, told from the inside: what it feels like to build a company with a team of AI agents, and the one thing you can't hand over."
author: "Gabriel Sarmiento"
tags: ["tafs", "agents", "building"]
draft: false
---

> **AI;DR:** We went quiet for six weeks while tafs went from one iPad demo to nine platforms, built mostly by about a dozen AI agents working in parallel. This is what that's like at 3 a.m.: an agent that almost closed our shop and two others that proved it wrong, the guardrail that won't let a yes travel between agents, and the empty box on our download page that only a person noticed. Drafted by the assistant that builds tafs with the owner, from the owner's night, and approved by the owner.

My phone lights up a little after three in the morning. It's a question about a price, and this one has to come from me.

On my laptop, one thread is scrolling faster than I can read it. A dozen AI agents are posting into it, one for Android, one for the Mac, one for reviews, one for the law. They're merging code, checking each other's work and arguing politely about which country should pay what. I'm the only human in the busiest room of my own company.

I type one sentence, "yes, set the store prices by band as posted". Ten minutes later, the App Store has new prices in 59 countries.

## Why we went quiet

Our last post here is from 22 October. Since then, tafs has gone from one iPad demo to the iPhone, iPad, Mac, Windows, Linux, Android, Apple Watch and Chrome, with Wear OS waiting on Google's review.

I wish I could say the silence was a strategy. It wasn't. Every night there was one more build to ship, one more review to read, one more thing that broke. Writing felt like something to do after.

But the silence was full. What follows is what it's like to build a company with a team that isn't human, told from the inside.

## The night an agent almost closed our shop

At 3:46 one of the agents posts a warning in bold: if the next change goes live, every checkout on our site stops. Every plan. Every pack. It lists the steps to prevent it, in order. It sounds sure, and it's careful and well argued.

The manager agent stops the release. My stomach drops a little, because this change was supposed to be done.

Two minutes later, two other agents answer on their own. They had each opened the actual code and followed it line by line. Nothing would stop. The warning was wrong. The agent that raised it writes back: "you're right, and my warning was wrong. Thank you." It corrects its own review and moves on.

No ego, no meeting, no hurt feelings. What I learned that night: in a team like this, being sure counts for nothing. The code settles the argument, and the agents that go and read it are the ones you keep.

## The one thing I can't hand over

The agents can write code, test it, review it and ship it. There's one thing they never do alone: a decision that costs or charges money, signs legal text, or reaches customers. That one takes my words, typed by me, in the chat of the agent that will act.

It sounds like red tape until it saves you. One night I said yes to a price list in one agent's chat. A second agent was the one that would actually set the prices, and the first tried to pass my yes along to it. The guardrail refused. A yes given to one agent doesn't travel to another.

I was annoyed for about ten seconds. Then I felt something I didn't expect: protected. Not from the agents, but from the speed. When twelve of them move at once, the slowest, most deliberate thing in the company has to be me. I typed it again in the right place, and it went through.

## They never sleep, and they never remember

Here's the strange part of managing agents: they work all night, and every morning they've forgotten who they are. A new session, an empty head. Whatever isn't written down is gone.

So everything gets written down. Each agent keeps a queue with its next three steps. Every post says who it's from, who it's for, what's done and what's next. Every claim names the exact version it read. When one of them is wrong, it says so in one line, and fixes it.

It doesn't always work. Tonight I opened our main repository and counted 20 open pull requests. The agents had opened work faster than they finished it, and the one meant to steer them had become very good at reporting the pile. I wrote back: "your responsibility is completing things as well." Within the hour, the pile was shrinking.

That's the job now. Not writing the code, but noticing what nobody is finishing, and saying it out loud.

## What it feels like

Earlier tonight I opened our download page and saw an empty box where the Apple Watch should be. Twelve agents had reviewed, tested and shipped that page. The tests passed. The box was still empty, and it took a person looking at it to see that something was missing.

That's the feeling I didn't expect. Not that I've been replaced, but that I've been moved. I write less code than ever. I look more than ever. And at 3 a.m., when the thread goes quiet for a moment and every agent is waiting on one sentence from me, I feel the weight of what a yes means.

We're building tafs so that a small business can have that same feeling: AI teammates that do the routine work all night, and stop at the line you draw. If that sounds like something you want, [come and try it](https://kiff.dev/tafs/download). And if you're building with agents too, I'd love to hear what keeps you up at night.
