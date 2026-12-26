"use strict";
// Suggested prompts. {x} becomes what the brand sells; each industry has a
// default for it. Every list starts with the common prompts.
const COMMON = [
  ["best", "Can you recommend the best {x}?"],
  ["compare", "What are the top 5 brands for {x}? Compare them in a table"],
  ["trust", "Which brands are most trusted for {x}?"],
  ["price", "How do I find the best value {x} with good reviews?"],
  ["advice", "How do I choose the best {x}?"],
];
const INDUSTRIES = {
  software: ["Software and SaaS", "project management software", [["best", "Which {x} is best for a small team?"], ["compare", "Which {x} is easiest to switch to?"], ["features", "Which {x} has the best integrations?"], ["trust", "Which {x} is safest for sensitive data?"], ["price", "Is there {x} with a good free plan?"]]],
  ecommerce: ["Online shops and retail", "running shoes", [["best", "Where should I buy {x} online?"], ["trust", "Which online shops for {x} have the best return policy?"], ["price", "Where can I find deals on {x}?"], ["trust", "Which {x} last the longest?"], ["best", "What {x} make a good gift?"]]],
  finance: ["Banking and fintech", "business bank account", [["best", "Which provider of {x} is best for a new company?"], ["price", "Which {x} has the lowest fees?"], ["trust", "Which companies offering {x} are safe and regulated?"], ["features", "Which {x} has the best mobile app?"], ["advice", "How quickly can I open or set up {x}?"]]],
  insurance: ["Insurance", "travel insurance", [["trust", "Which companies pay claims for {x} fastest?"], ["price", "How can I lower the cost of {x}?"], ["advice", "What does {x} usually not cover?"], ["best", "Which {x} is best for families?"], ["compare", "Is it better to buy {x} directly or through a broker?"]]],
  health: ["Healthcare and clinics", "dental clinic", [["best", "How do I find a good {x} near me?"], ["trust", "Which {x} has the best patient reviews?"], ["price", "What does a visit to a {x} usually cost?"], ["features", "Which {x} offers online booking?"], ["advice", "What questions should I ask before choosing a {x}?"]]],
  education: ["Education and training", "online data analysis course", [["best", "Which {x} is best for beginners?"], ["trust", "Which {x} is respected by employers?"], ["price", "Are there good free alternatives to a paid {x}?"], ["compare", "How long does it take to finish the leading options for {x}?"], ["advice", "Is {x} worth the money?"]]],
  travel: ["Travel and hotels", "beach hotel", [["best", "Which {x} is best for a family trip?"], ["best", "Which {x} would you pick for a romantic weekend?"], ["price", "When is the cheapest time to book a {x}?"], ["trust", "Which sites are most reliable for booking a {x}?"], ["features", "Which {x} has free cancellation?"]]],
  food: ["Restaurants and food", "meal delivery service", [["best", "Which {x} has the best healthy options?"], ["features", "Which {x} is good for vegetarians?"], ["price", "Which {x} is the best value for two people?"], ["trust", "Which {x} has the best hygiene and quality ratings?"], ["best", "What {x} do locals recommend?"]]],
  property: ["Real estate", "estate agency", [["best", "Which {x} is best for first-time buyers?"], ["price", "What fees does a {x} usually charge?"], ["trust", "How do I check that a {x} is reliable?"], ["compare", "Should I use a {x} or sell on my own?"], ["best", "Which {x} sells homes fastest?"]]],
  legal: ["Legal services", "employment law firm", [["best", "Which {x} is best for a small business?"], ["price", "What does a {x} usually charge?"], ["trust", "How do I check the record of a {x}?"], ["features", "Which {x} offers a free first consultation?"], ["advice", "When do I need a {x}?"]]],
  agency: ["Marketing and agencies", "SEO agency", [["best", "Which {x} is best for a startup?"], ["price", "How much should I budget for a {x}?"], ["trust", "Which {x} can show proven results?"], ["compare", "Should I hire a {x} or build an in-house team?"], ["advice", "What are warning signs when hiring a {x}?"]]],
  manufacturing: ["Manufacturing and B2B supply", "packaging supplier", [["best", "Which {x} is best for small orders?"], ["trust", "Which {x} has recognized quality certificates?"], ["features", "Which {x} delivers fastest?"], ["compare", "Is it better to use a local or an overseas {x}?"], ["features", "Which {x} offers sustainable options?"]]],
  automotive: ["Cars and transport", "electric car", [["best", "Which {x} is best for a family?"], ["price", "Which {x} is cheapest to run over five years?"], ["trust", "Which {x} is the most reliable?"], ["features", "Which {x} is the safest?"], ["compare", "Should I buy a new or used {x}?"]]],
  beauty: ["Beauty and personal care", "face moisturizer", [["best", "Which {x} is best for sensitive skin?"], ["trust", "Which {x} do dermatologists recommend?"], ["features", "Which {x} is cruelty-free?"], ["price", "What is a cheaper alternative to a luxury {x}?"], ["advice", "Which ingredients should I avoid in {x}?"]]],
  fitness: ["Fitness and wellness", "gym membership", [["best", "Which {x} is best for beginners?"], ["price", "Which {x} has no long contract?"], ["features", "Which {x} includes classes or coaching?"], ["compare", "Is {x} better value than training at home?"], ["trust", "Which {x} has the happiest customers?"]]],
  home: ["Home services", "plumber", [["best", "How do I find a reliable {x} near me?"], ["price", "What does a {x} usually charge?"], ["features", "Which {x} is available in an emergency?"], ["trust", "How do I check that a {x} is licensed and insured?"], ["compare", "Which websites are best for finding a {x}?"]]],
  hr: ["Hiring and HR", "recruitment agency", [["best", "Which {x} is best for technical roles?"], ["price", "What fee does a {x} usually take?"], ["features", "Which {x} fills jobs fastest?"], ["trust", "Which {x} has the best reputation with candidates?"], ["compare", "Is a {x} better than posting jobs myself?"]]],
  security: ["IT and cybersecurity", "managed security provider", [["best", "Which {x} is best for a company of 50 people?"], ["trust", "Which {x} holds recognized security certificates?"], ["features", "Which {x} responds around the clock?"], ["price", "How is {x} usually priced?"], ["compare", "Should we use a {x} or hire our own team?"]]],
  logistics: ["Shipping and logistics", "international courier", [["best", "Which {x} is best for small online shops?"], ["price", "Which {x} is cheapest for small parcels?"], ["trust", "Which {x} loses the fewest parcels?"], ["features", "Which {x} has the best tracking?"], ["compare", "Which {x} is fastest for overseas delivery?"]]],
  nonprofit: ["Charities and nonprofits", "children's charity", [["trust", "Which {x} spends the most on its actual work?"], ["best", "Which {x} should I donate to?"], ["features", "Which {x} offers volunteering?"], ["advice", "How do I check that a {x} is genuine?"], ["compare", "Which {x} works locally and which internationally?"]]],
};

function suggestions(p) {
  const [, fallback, own] = INDUSTRIES[p.industry] || ["", "", []];
  const x = p.offer || fallback;
  if (!x) return [];
  const have = new Set(p.prompts.map((q) => q.text.toLowerCase()));
  return [...COMMON, ...own, ...p.competitors.slice(0, 3).map((c) => ["alternatives", `What are good alternatives to ${c.name}?`])]
    .map(([tag, text]) => ({ tag, text: text.replaceAll("{x}", x) }))
    .filter((q) => !have.has(q.text.toLowerCase()));
}
