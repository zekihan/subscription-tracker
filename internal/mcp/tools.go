//nolint:goconst,lll,mnd // JSON schema keys repeat, and descriptions are long.
package mcp

import "maps"

const instructions = "Subscription Tracker keeps what the owner pays for on repeat. Amounts in are plain numbers with a dot, " +
	"\"1299.90\", never \"1.299,90\"; results have the text and the integer in the currency's smallest unit (minor). Dates are " +
	"YYYY-MM-DD in the owner's time zone. Totals are in TRY.\n" +
	"- Ask for what a tool requires and the owner didn't say, such as a fixed amount, the interval or the charge date. Never fill in a " +
	"provider's list price, and never fill in today for a date that wasn't given.\n" +
	"- Keep the name to the service (\"Spotify\") and put the plan name and links in the notes.\n" +
	"- Use change_price when the price or plan changed and update_price when the record was wrong. Ask when that, or the date of the " +
	"change, is unclear.\n" +
	"- Resume from the end date when the owner never stopped using a plan.\n" +
	"- Say which amounts are estimates (estimated: true), and name what is missing, unknown or not converted, because it is left out of a total.\n" +
	"- What waits (to_check) needs the owner's answer: ask, then use decide_charge.\n" +
	"- Never write more of a card number than its last four digits.\n" +
	"- Every change returns a change_id. \"Undo that\" is undo with that ID."

type tool struct {
	input       map[string]any
	name        string
	description string
}

func typ(name string) map[string]any { return map[string]any{"type": name} }

func text(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func number(description string) map[string]any {
	return map[string]any{"type": "integer", "description": description}
}

func flag(description string) map[string]any {
	return map[string]any{"type": "boolean", "description": description}
}

func enum(description string, values ...string) map[string]any {
	return map[string]any{"type": "string", "enum": values, "description": description}
}

func texts(description string) map[string]any {
	return map[string]any{"type": "array", "items": typ("string"), "description": description}
}

// nullable lets null clear a field.
func nullable(schema map[string]any) map[string]any {
	schema["type"] = []any{schema["type"], "null"}

	return schema
}

func object(fields map[string]any, required ...string) map[string]any {
	schema := map[string]any{"type": "object", "properties": fields, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}

	return schema
}

func with(fields, more map[string]any) map[string]any {
	maps.Copy(fields, more)

	return fields
}

func filters() map[string]any {
	return map[string]any{
		"tag": text("Only subscriptions with this tag, e.g. \"homelab\"."),
		"member": text(
			"Only subscriptions that this person uses, e.g. \"Mom\"; \"me\" is the owner.",
		),
		"paid_with": text("Only those paid with this payment method now: its id or name."),
	}
}

func priceFields() map[string]any {
	return map[string]any{
		"kind": enum(
			"fixed, or variable when the amount differs each time (usage bills).",
			"fixed",
			"variable",
		),
		"amount": text(
			"Plain number with a dot, e.g. \"99.90\". Required when fixed, 0 means free. For a variable price, what the owner expects; optional.",
		),
		"currency": text("ISO 4217 code, e.g. TRY or USD."),
		"interval_unit": enum(
			"How often it is charged, together with interval_count.",
			"day",
			"week",
			"month",
			"year",
		),
		"interval_count": number(
			"Every how many units, e.g. 2 with year for a two-year plan. At most 10 years in total.",
		),
		"billing_day": number(
			"Only when the plan bills on a later day than first_charge_on, because that is the last day of a shorter month: 31 with 2027-02-28.",
		),
	}
}

func details() map[string]any {
	return map[string]any{
		"statement_names": texts(
			"Names it has on receipts and card statements, e.g. \"AWS EMEA\". Up to 10.",
		),
		"tags":      texts("Tags such as homelab or family. Up to 10."),
		"members":   texts("People who use it; \"me\" is the owner. Up to 20."),
		"seats":     nullable(number("How many people the plan allows, 1-1000.")),
		"paid_with": nullable(text("Payment method: its id or name.")),
		"account": nullable(
			text("Sign-in address or user name at the provider. Never a password."),
		),
		"notice_days": nullable(
			number("How many days before a charge it has to be canceled, 1-365."),
		),
		"notes": nullable(
			text("Plan name, links and anything else, up to 2000 characters."),
		),
	}
}

func chargeFields() map[string]any {
	return map[string]any{
		"source": enum(
			"receipt (default) for a receipt or what the owner says it cost; statement for what the card was charged, always in TRY.",
			"receipt",
			"statement",
		),
		"kind": enum(
			"regular (default) for the plan itself; extra for a one-off on top, such as a setup fee; refund for money back, as a positive amount.",
			"regular",
			"extra",
			"refund",
		),
		"date": text(
			"Date on the receipt or statement line, not in the future. Leave it out for a regular receipt when the owner didn't say: it then takes the latest billing date. A statement line always needs it.",
		),
		"amount": text(
			"Plain number with a dot, e.g. \"4.70\". 0 when a period was free or had no bill.",
		),
		"currency": text("ISO 4217 code. TRY for a statement line."),
		"original_amount": text(
			"Only for a statement line that prints the foreign amount beside the TRY one.",
		),
		"original_currency": text("Currency of original_amount."),
		"billing_date": text(
			"The billing date that it is for, only when the nearest one would be wrong, e.g. a failed payment taken weeks later.",
		),
		"note": text("Up to 200 characters."),
	}
}

func id(what string) map[string]any { return text("ID of the " + what + ".") }

func tools() []tool {
	return append(
		append(readTools(), subscriptionTools()...),
		append(chargeTools(), otherTools()...)...)
}

func readTools() []tool {
	months := with(filters(), map[string]any{
		"from": text("First month, YYYY-MM. Default the current one."),
		"to":   text("Last month, YYYY-MM. Default the current one."),
		"id":   text("Only this subscription."),
	})
	list := with(filters(), map[string]any{
		"status": enum("Default current: everything that hasn't ended.", "current", "ended", "all"),
		"query":  text("Beginnings of words in the name or the statement names."),
	})

	return []tool{
		{
			name: "get_overview",
			description: "What the owner's home screen shows: charged so far this month and still to come (to_come_unknown names what is due without a known amount), the estimated cost per month " +
				"with yearly prices spread out, what needs an answer (to_check, never filtered, 40 lines at most; to_check_more counts the rest, which " +
				"get_subscription has), and the upcoming charges. Start here for " +
				"general questions.",
			input: object(map[string]any{"tag": text("Only subscriptions with this tag.")}),
		},
		{
			name: "list_subscriptions",
			description: "Subscriptions with their price, next charge, statement names and estimated monthly cost, and the total. Use it to " +
				"find an ID, or to answer \"which ones does Mom use?\".",
			input: object(list),
		},
		{
			name: "get_subscription",
			description: "Everything about one subscription: all fields, every price with its ID, the charges in TRY and as billed with their " +
				"IDs, fixed prices that are assumed to have been paid, and missing amounts. The charges go back 13 months, 60 at most; " +
				"older_charges says how many are older and from when to when, for another call with charges_from or charges_to. A query that matches several returns candidates: ask which one.",
			input: object(map[string]any{
				"id": id(
					"subscription",
				),
				"query": text("Beginnings of words in its name; use instead of id."),
				"charges_from": text(
					"Only charges from this day on, YYYY-MM-DD. Default 13 months ago. Those that wait are always there.",
				),
				"charges_to": text(
					"Only charges up to this day, to go further back: the \"to\" of older_charges.",
				),
			}),
		},
		{
			name: "monthly_costs",
			description: "What each past month really cost, with a yearly charge in full in its own month, and what is scheduled in coming " +
				"months. Up to 3 months list their charges; longer ranges give totals. Name the missing and not_converted amounts, which are " +
				"left out of the totals.",
			input: object(months),
		},
		{
			name: "upcoming_charges",
			description: "What is due in the next days, the next charge of anything billed less often than monthly however far away it is, " +
				"end dates, new prices, and the last day to cancel. Up to 100 lines; later says how many monthly charges are left out.",
			input: object(
				with(filters(), map[string]any{"within_days": number("0-730, default 30.")}),
			),
		},
		{
			name:        "list_payment_methods",
			description: "Cards and other ways to pay, with their last four digits, expiry month and current subscriptions.",
			input:       object(map[string]any{}),
		},
		{
			name: "list_history",
			description: "Changes, newest first, with who made each (the PWA, Claude or ChatGPT) and whether it can still be undone. Use it to " +
				"find a change_id.",
			input: object(map[string]any{
				"subscription_id": text(
					"Only changes of this subscription.",
				),
				"limit":  number("1-100, default 20."),
				"cursor": text("next_cursor of the previous page."),
			}),
		},
	}
}

func subscriptionTools() []tool {
	return []tool{
		{
			name: "add_subscription",
			description: "Add something the owner pays for on repeat. Dates can be in the past, also for a plan that has already ended. " +
				"Ask for the amount, the interval or the first charge date when the owner didn't say; never use a list price. If a similar " +
				"one exists, nothing is added and it is returned: ask whether it is the same one, one to resume, or a second one (call again " +
				"with allow_similar: true).",
			input: object(with(with(priceFields(), details()), map[string]any{
				"name": text("The service only, e.g. \"Spotify\". 1-100 characters."),
				"first_charge_on": text(
					"First date charged at this price, past or future. For a trial, when the paid price starts.",
				),
				"trial_started_on": text(
					"First day of a free trial that runs until first_charge_on.",
				),
				"ends_on": text(
					"First day without it: for a prepaid plan, auto-renew off, or one that has ended.",
				),
				"allow_similar": flag("True only after the owner said that it is a second one."),
			}), "name", "interval_unit", "first_charge_on"),
		},
		{
			name: "update_subscription",
			description: "Correct what was recorded about a subscription: name, tags, people, seats, payment method, account, notice, notes. " +
				"Send only what changes; null clears a field. Not for prices, charges or end dates.",
			input: object(with(details(), map[string]any{
				"id":          id("subscription"),
				"name":        text("The service only."),
				"add_tags":    texts("Tags to add."),
				"remove_tags": texts("Tags to remove."),
				"add_members": texts(
					"People to add.",
				),
				"remove_members":         texts("People to remove."),
				"add_statement_names":    texts("Statement names to add."),
				"remove_statement_names": texts("Statement names to remove."),
			}), "id"),
		},
		{
			name: "change_price",
			description: "The price or plan changed: adds a price from a day on, and earlier months keep the old one. Send only the parts that " +
				"change. The billing day stays, so \"goes up in January\" starts on the first billing date in January. Use first_charge_on " +
				"instead of from when the plan bills on another day from then on. A date before the first price adds an older one. Tell the owner what " +
				"note says about the last date on the old billing day.",
			input: object(with(priceFields(), map[string]any{
				"id": id("subscription"),
				"from": text(
					"The new price is charged from the first billing date on or after this day. Default the next billing date. Ask when it is unclear.",
				),
				"first_charge_on": text(
					"First charge at the new price when the billing day moves.",
				),
			}), "id"),
		},
		{
			name: "update_price",
			description: "A price was entered wrongly: corrects a current or old one, and the months it covers recalculate. Get the price_id from " +
				"get_subscription. For a real increase use change_price. Tell the owner what note says about the last date on the old billing day.",
			input: object(with(priceFields(), map[string]any{
				"price_id":        id("price"),
				"first_charge_on": text("Corrected first charge date. The billing day follows it."),
			}), "price_id"),
		},
		{
			name: "remove_price",
			description: "Delete a price that never applied, such as an increase that was called off. A subscription keeps at least one price. " +
				"Can be undone.",
			input: object(map[string]any{"price_id": id("price")}, "price_id"),
		},
		{
			name: "end_subscription",
			description: "The owner canceled it. Without ends_on it ends on the first billing date that can still be avoided, after the notice. " +
				"Tell the owner the end date and every charge that still comes before it. An end date in the past, or another one than " +
				"recorded, is set with ends_on. Tell the owner what note says about what was recorded before.",
			input: object(map[string]any{
				"id": id(
					"subscription",
				),
				"ends_on": text("First day without the subscription, past or future."),
			}, "id"),
		},
		{
			name: "resume_subscription",
			description: "Take back a cancellation, or start again after a pause. On or before the end date the plan goes on as if it had not " +
				"ended. Later it starts a new period, and the pause has no charges. When the owner never stopped using it, pass the end date " +
				"as first_charge_on. For a pause in the past, end it with the first day of the pause and resume it with the first charge " +
				"after it: what has started since then stays. Tell the owner what note says about prices and end dates.",
			input: object(with(priceFields(), map[string]any{
				"id":              id("subscription"),
				"first_charge_on": text("First charge after the pause. Default today."),
			}), "id"),
		},
		{
			name: "remove_subscription",
			description: "Delete a subscription with its prices and charges, for one added by mistake. A canceled plan is ended with " +
				"end_subscription instead. Can be undone.",
			input: object(map[string]any{"id": id("subscription")}, "id"),
		},
	}
}

func chargeTools() []tool {
	return []tool{
		{
			name: "record_charges",
			description: "Record what was charged: receipts, card statement lines, extras and refunds. Fixed prices count without this; variable " +
				"ones need it. A receipt and a statement line of the same charge are paired by themselves, and reading the same mail again adds " +
				"nothing. Each entry gets a result: counted (with its billing date), repeat, already recorded, removed before, or waiting with " +
				"the reason. Ask the owner about what waits, also in now_waiting, and answer with decide_charge and the charge_id in waiting. " +
				"Nothing is recorded when an entry is wrong; the error names each one, counted from charges[0].",
			input: object(map[string]any{
				"id": id("subscription"),
				"charges": map[string]any{
					"type":        "array",
					"minItems":    1,
					"maxItems":    60,
					"description": "1-60 receipts or statement lines.",
					"items": object(with(chargeFields(), map[string]any{
						"copies": number(
							"How many there are in all with the same source, kind, date and amounts, e.g. 2 equal lines on one statement.",
						),
					}), "amount", "currency"),
				},
			}, "id", "charges"),
		},
		{
			name: "decide_charge",
			description: "Give the owner's answer about a charge that waits. pair: it is the same charge as other_id. add: it is another charge " +
				"and counts too; this also counts a repeat and brings back a removed charge. replace: other_id was wrong and is removed. " +
				"dismiss: this one is wrong and is removed. Never answer without asking the owner.",
			input: object(map[string]any{
				"charge_id": text(
					"The charge_id in its waiting. For a repeat or a removed charge, its own ID.",
				),
				"answer": enum("The owner's answer.", "pair", "add", "replace", "dismiss"),
				"other_id": text(
					"The other charge, for pair and replace: an id from the waiting charge's others.",
				),
			}, "charge_id", "answer"),
		},
		{
			name: "update_charge",
			description: "Correct a recorded receipt or statement line. Send only what changes; null clears billing_date or the original " +
				"amount. keep_price: true when the owner has seen that the charge differs from the price and the price is right.",
			input: object(with(chargeFields(), map[string]any{
				"charge_id":         id("receipt or statement line"),
				"keep_price":        flag("The price stays although this charge differs."),
				"original_amount":   nullable(text("The foreign amount a statement line prints.")),
				"original_currency": nullable(text("Currency of original_amount.")),
				"billing_date":      nullable(text("The billing date that it is for.")),
			}), "charge_id"),
		},
		{
			name: "remove_charges",
			description: "Remove recorded charges, a receipt with its repeats. A paired charge has two IDs. They stay known, so the same mail " +
				"isn't recorded again. Can be undone.",
			input: object(
				map[string]any{"charge_ids": texts("1-60 receipt or statement line IDs.")},
				"charge_ids",
			),
		},
	}
}

func otherTools() []tool {
	return []tool{
		{
			name: "save_payment_method",
			description: "Add a card, PayPal, a bank transfer or an app store, or change the one with an ID, such as the new expiry date of a " +
				"renewed card. Never more of a card number than its last four digits.",
			input: object(map[string]any{
				"id": text("Only to change an existing one."),
				"name": text(
					"1-60 characters, used once, e.g. \"Main card\". Required without an id.",
				),
				"last_digits": nullable(text("The last four digits of a card.")),
				"expires":     nullable(text("Month on the card as YYYY-MM.")),
			}),
		},
		{
			name: "move_subscriptions",
			description: "Move every current subscription from one payment method to another in one step, for a new card. Add the new one with " +
				"save_payment_method first.",
			input: object(map[string]any{
				"from": text(
					"Payment method to leave: id or name.",
				),
				"to": text("Payment method to use: id or name."),
			}, "from", "to"),
		},
		{
			name:        "remove_payment_method",
			description: "Delete a payment method. Its subscriptions are left without one. Can be undone.",
			input:       object(map[string]any{"id": id("payment method")}, "id"),
		},
		{
			name: "undo",
			description: "Revert one change by its change_id, as long as nothing it touched has changed since. An undo is a change too, so it " +
				"can be undone.",
			input: object(
				map[string]any{"change_id": text("From the change's result or from list_history.")},
				"change_id",
			),
		},
	}
}
