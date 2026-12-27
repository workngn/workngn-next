"use strict";

// Only the server chooses the limit and assigns jobs. These reservations cover
// the short gap before a new job appears in a workspace snapshot.
class LocalJobs {
  limit = 1;
  starting = new Set();
  stopping = new Set();

  configure(limit) {
    this.limit = limit === 2 ? 2 : 1;
  }

  count(tickets) {
    const ids = new Set(this.starting);
    for (const t of tickets) {
      if (t.provider === "demo" && t.status === "running") ids.add(t.id);
    }
    return ids.size;
  }

  canStart(ticket, tickets) {
    return ticket.provider === "demo" && ["backlog", "failed"].includes(ticket.status) &&
      !this.starting.has(ticket.id) && this.count(tickets) < this.limit &&
      !tickets.some(t => t.status === "running" && t.provider !== "demo");
  }

  canStop(ticket) {
    return ticket.provider === "demo" && ticket.status === "running" &&
      Boolean(ticket.runID) && !this.stopping.has(ticket.runID);
  }
}
