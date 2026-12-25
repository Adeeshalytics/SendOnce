# Stopping n8n from charging twice

*Draft. The section on outside users is empty until real people have tried it.*

## The problem

An n8n workflow charges a card. The payment API takes the money, but its reply is
lost. n8n sees a timeout, tries again, and the customer pays twice. I reproduced this
with n8n 3.7.6 and a fake payment API: n8n reported success, with two charges for one
order.

The cause is a missing third answer. A timeout does not mean "failed". It means
"unknown".

## The approach

SendOnce sits between n8n and the payment API and writes down each action *before*
sending it. After a lost reply it knows that a request may have left. It then does one
of three things:

- resends with the same idempotency key, if the provider supports keys
- looks the action up, if it does not
- waits for a person, if neither settles it. They can confirm that it happened, or
  release it for retry

It never treats "not found" as proof, because a slow request can still arrive.

## What I measured

| Test                                      | Result                                                |
| ----------------------------------------- | ----------------------------------------------------- |
| Same n8n failure through the gateway      | 1 charge in all 6 cases                               |
| 1,000 simulated runs with crashes         | 0 broke the promise, 0 stuck                          |
| Two planted bugs                          | Caught in 81 and 191 of 1,000 runs                    |
| Real gateway process killed 4 times       | 48 orders, 1 charge each                              |
| Node on a fresh n8n                       | Installed from npm and ran in 47 to 62 seconds        |
| Rule-based reviewer on 50 made-up cases   | 37 correct, 9 unsafe releases                         |
| AI agent on the same cases                | 42 correct, 0 unsafe releases                         |

In the simulation, 0.6% of runs ended UNKNOWN with provider keys, and 27.8% without.
The faults are far more frequent than in real life, so only the gap between the two
numbers means something: provider keys do most of the work.

## Did the AI agent help?

On these cases, yes, mostly by being careful. It never recommended an unsafe release,
where the rules did so 9 times. All 8 of its mistakes were "ask a person" when the
evidence was already clear.

The comparison favours the agent. Every case the rules got wrong depends on a written
note, which they cannot read. The cases, the labels and the agent's instructions also
come from the same author, and this is a single run of one model,
`gemini-3.5-flash-lite`.

That is why the agent only recommends. Its token cannot release anything, so a wrong
answer costs a reviewer some time, not a customer some money.

## What it does not do

- It does not promise "exactly once". No system between two others can.
- Without provider keys, a human release followed by a very late send can still charge
  twice. The simulator found this in 5 of 101 released runs, and a named test keeps
  it visible.
- It has only been used with a fake payment API, never with real money.

## What I learned from the tests

My first version of the checker reported 1,000 passing runs, but its totals added up
to 998. When a crash hit the very first save, the checker lost track of the action and
skipped it without saying so. The gateway was fine; the test was not. Planted bugs show
that a checker can fail. Totals that add up show that it looked at everything.

The agent test taught me the same lesson. In its first run Gemini was overloaded, and the
script counted every outage as a wrong answer. A missing answer is not a wrong answer,
just as a missing reply is not a failed charge.

## Outside users

Nobody outside the project has used it yet.
