package todo

import (
	"strings"
)

// After an update, the list's tasks and the user's merge requests are linked by their Jira keys:
// a task with a key gets the MRs whose title or branch has it, and a task with an MR gets the
// keys of its title and branch. Claude matches the rest by what they are about.

// crossLink links the open tasks of text with mrs by their Jira keys.
func crossLink(text string, mrs []gitlabMR) string {
	if len(mrs) == 0 {
		return text
	}
	type mr struct {
		link, name string
		keys       []string
	}
	var known []mr
	for _, m := range mrs {
		if l := MR.FindStringSubmatch(m.URL); l != nil {
			keys := Key.FindAllString(m.Title+" "+strings.ToUpper(m.Branch), -1)
			known = append(known, mr{l[0], mrName(l), keys})
		}
	}
	all := lines(text)
	for n, line := range all {
		p := lineRE.FindStringSubmatch(line)
		if p == nil || p[2] != "-" || p[1] == "" { // open tasks, not themes
			continue
		}
		body := p[3]
		keys, links := map[string]bool{}, linksOf(body)
		for _, k := range Key.FindAllString(body, -1) {
			keys[k] = true
		}
		var add []string
		for _, m := range known {
			shares := false
			for _, k := range m.keys {
				shares = shares || keys[k]
			}
			switch {
			case shares && !links[m.name]:
				links[m.name] = true
				add = append(add, m.link)
			case links[m.name]:
				for _, k := range m.keys {
					if !keys[k] {
						keys[k] = true
						add = append(add, k)
					}
				}
			}
		}
		if len(add) == 0 {
			continue
		}
		sep := " "
		if !Key.MatchString(body) && !MR.MatchString(body) {
			sep = " - " // its first refs: after the details, as the list has them
		}
		body += sep + strings.Join(add, " ")
		all[n] = p[1] + p[2] + " " + body
		if p[4] != "" {
			all[n] += " ^" + p[4]
		}
	}
	return strings.Join(all, "\n") + "\n"
}
