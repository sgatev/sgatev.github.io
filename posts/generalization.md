---
title: Generalization
date: 2025-08-30
---

Imagine trying to design the ultimate tool — one that can do everything you’ll
ever need. Chances are, you’d end up with a clumsy compromise. Like a Swiss Army
knife: good enough for many jobs, but never the best tool for any of them. On
the other hand, a tool built for a single task can excel at it, but won’t help
when the problem changes.

General systems are versatile. They make few assumptions about their
environment, which means they can adapt to a wide range of situations. But that
flexibility comes at a cost: general systems often leave performance on the
table. They have to prepare for possibilities that may never happen instead of
exploiting structure when it’s available.

Specialized systems flip the tradeoff. They take advantage of specific
constraints to achieve speed, precision, or efficiency that general systems
can’t match. A factory line designed to produce one kind of widget is far more
efficient than a workshop that can make anything. Within their intended context,
specialized systems excel, but step outside that context, and they often do
worse than a general system would. That tension runs through every kind of
design. The more assumptions we bake in, the more efficient we get and the less
adaptable we become.

In practice, we rarely make this choice once for a whole system. Most systems
are made of parts, and each part can make its own tradeoff. Medicine is a good
example. A general practitioner sees patients with any kind of problem.
Specialists see a narrow range of problems, but know them in much more detail.
Together, they can handle both common and rare cases. Combining parts has its
own costs, though. Patients sometimes get sent to the wrong specialist, and
every referral adds delay.

One way to combine them is to specialize for the common case and keep a general
path for everything else. A supermarket express lane works this way. Many
shoppers only buy a few items, and a lane just for them moves faster than a
regular checkout. Everyone else still uses the regular lanes. This works because
the common case is where specialization pays off the most. The more often it’s
used, the more the savings add up. When it’s not clear how to split a system,
this is a reasonable place to start.
