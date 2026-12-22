# Transparent pricing

This is how tafs works out the credits a run uses. The code is in api/internal/meter.

A run's credits. When a taf's run ends, its AI cost (what its model turns cost, in US dollars) is read in euros at a fixed 1.08 dollars to the euro, then counted at 4 credits per euro cent, rounded up once for the whole run. A run that cost anything uses at least 1 credit. For example, a run whose AI cost $0.27 is €0.25, which is 100 credits.

What a credit costs. On Company, a credit beyond the included ones costs €0.01, so you pay four times the run's AI cost. Solo includes 500 credits a month for €12.45; on Solo, more credits come in packs, from 500 credits for €11.70 (kiff.dev/docs/tafs-credits).

Never counted:
- a trial of a new version, which sends nothing;
- a run that failed on our side;
- Coach, setting your tafs up, within its fair use: about €10 of AI per billing period, about 4 new jobs, after which its runs use credits too.

Counted: a run whose calls KIFF refused, or that you declined, still used its AI, so it uses credits.

With no plan, or once a plan ends, no taf you've started runs, and KIFF refuses its calls, a connected app's reads included. Before you start a taf, you can practise with it: it looks at your own things and sends nothing. Coach can look at an app you've connected, too. Both come out of one small allowance per account, with Coach's own runs, once. It costs you nothing, and it isn't a trial. Your tafs can still be read, and Coach can still stop a run or pause a schedule, since that only lessens what runs. You approve each one, as before.

Prices, what's included and VAT are on kiff.dev/tafs/pricing; the Terms (§8) are the contract.
