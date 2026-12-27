export function estimate(value) {
  if (value == null || value === "") return "Unestimated";
  return value + (value === "1" ? " point" : " points");
}

export function totals(items, selected) {
  let points = 0, missing = 0;
  for (const item of items) {
    if (selected && !selected.has(item.id)) continue;
    if (item.storyPoints == null || item.storyPoints === "") missing++;
    else points += Number(item.storyPoints);
  }
  return points + (points === 1 ? " story point" : " story points") + " · " + missing + " unestimated";
}
