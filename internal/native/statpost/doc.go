// Package statpost sends AllStarLink "statpost" status reports, as the
// stock app_rpt does, so stats.allstarlink.org shows the node online with
// its links. Each report is one HTTP GET whose query carries the node
// number and a few counters; no password is ever sent.
package statpost
