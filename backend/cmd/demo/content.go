package main

type m = map[string]any

func text(title, body string, min int) m {
	return m{"title": title, "kind": "text", "body": body, "minutes": min}
}

var courses = []m{
	{
		"title": "Workshop Safety Essentials", "category": "Engineering",
		"summary":  "The habits and rules that keep you and others safe in a workshop: PPE, hazards, machinery and emergencies.",
		"outcomes": []string{"Select and wear the right PPE for a task", "Recognise common workshop hazards", "Respond correctly to an emergency"},
		"modules": []m{
			{"title": "Personal protective equipment", "lessons": []m{
				text("Why PPE is the last line of defence", "## Why PPE matters\n\nProtective equipment does not remove a hazard; it reduces the harm if something goes wrong. Always try to remove or guard the hazard first, then reach for PPE.\n\n**The hierarchy of control**\n\n1. Eliminate the hazard\n2. Substitute something safer\n3. Guard or isolate it\n4. Change how the work is done\n5. Protective equipment", 8),
				text("Choosing eye, ear and hand protection", "## Match the protection to the task\n\n- **Eyes:** safety glasses for general work, goggles for splash, a face shield for grinding.\n- **Ears:** hearing protection above 85 dB(A). If you must raise your voice to be heard at arm's length, it is too loud.\n- **Hands:** cut-resistant gloves for sharp edges, but never near rotating machinery where they can be caught.\n\nInspect equipment before each use and replace anything cracked, worn or contaminated.", 10),
			}},
			{"title": "Machinery and hazards", "lessons": []m{
				text("Guards, isolation and lock-out", "## Never bypass a guard\n\nGuards exist because someone was injured without one. If a guard prevents a job from being done, stop and ask.\n\n**Lock-out / tag-out** before cleaning, clearing a jam or changing a tool:\n\n1. Stop the machine and isolate the power\n2. Fit your personal lock and tag\n3. Prove the machine is dead by trying to start it\n4. Only then begin work", 12),
				text("Housekeeping and slips, trips and falls", "## A tidy workshop is a safer workshop\n\nMost workshop injuries are not dramatic. They are slips on spilled coolant, trips over offcuts and cables, and strains from poor lifting. Clean up as you go, keep walkways clear, and report spills immediately.", 6),
			}},
			{"title": "Emergencies", "lessons": []m{
				text("Fire, first aid and raising the alarm", "## Know before you need it\n\nOn your first day, find: the nearest exit, the assembly point, the fire extinguishers and what they are for, and the first-aid kit and the names of the first aiders.\n\n**If there is a fire:** raise the alarm, leave by the nearest safe exit, and go to the assembly point. Only tackle a small fire if you are trained and your exit is behind you.", 10),
			}},
		},
	},
	{
		"title": "Data Literacy Foundations", "category": "Data & Digital",
		"summary":  "Read, question and communicate with data: types of data, spotting misleading charts and summarising results honestly.",
		"outcomes": []string{"Distinguish categorical and numerical data", "Read a chart critically", "Summarise a dataset with the right statistic"},
		"modules": []m{
			{"title": "What data is", "lessons": []m{
				text("Types of data", "## Categories and numbers\n\n**Categorical** data puts things into groups (colour, department, pass/fail). **Numerical** data measures a quantity (height, cost, time).\n\nThe type decides what you can sensibly do: you can average heights, but you cannot average departments.", 7),
				text("Where data comes from", "## Source matters\n\nBefore trusting a number, ask: who collected it, how, and why? A survey of people who chose to reply is not a sample of everyone. Data collected for one purpose is often a poor fit for another.", 7),
			}},
			{"title": "Reading charts", "lessons": []m{
				text("Spotting misleading charts", "## Three quick checks\n\n1. **Does the axis start at zero?** A truncated bar chart exaggerates small differences.\n2. **What is being compared?** Totals can hide that one group is simply larger.\n3. **Is the time window chosen to flatter the story?**", 9),
				text("Averages: mean, median and mode", "## Pick the right average\n\nThe **mean** is pulled by extreme values. The **median** is the middle value and resists outliers, which is why house prices and incomes are reported as medians.\n\nIf the mean and median differ a lot, the data is skewed. Say so.", 9),
			}},
		},
	},
	{
		"title": "Clear Writing at Work", "category": "Professional Skills",
		"summary":  "Write emails, reports and instructions that people read, understand and act on.",
		"outcomes": []string{"Structure a message around the reader's needs", "Edit for brevity and clarity"},
		"modules": []m{
			{"title": "Before you write", "lessons": []m{
				text("Know your reader and your point", "## Two questions first\n\n1. **Who is reading, and what do they already know?**\n2. **What do I want them to do or understand afterwards?**\n\nIf you cannot answer the second in one sentence, you are not ready to write.", 6),
			}},
			{"title": "Making it clear", "lessons": []m{
				text("Lead with the point", "## Put the conclusion first\n\nBusy readers may stop after two lines. Start with the decision, request or finding, then give the reason and the detail.", 6),
				text("Edit ruthlessly", "## Cut, then cut again\n\nRemove words that add nothing (\"in order to\" becomes \"to\"). Prefer short sentences and concrete verbs. Read it aloud: where you stumble, the reader will too.", 8),
			}},
		},
	},
}
