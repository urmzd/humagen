import assert from "node:assert/strict";
import { afterEach, test } from "node:test";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useEffect, useState } from "react";

afterEach(cleanup);

/** Reads something, then starts its answer in an effect, as a form that follows what is saved does. */
function Page() {
  const [read, setRead] = useState(false);
  const [answer, setAnswer] = useState("");
  useEffect(() => {
    const timer = setTimeout(() => setRead(true), 5);
    return () => clearTimeout(timer);
  }, []);
  useEffect(() => {
    if (read) setAnswer("saved");
  }, [read]);
  if (!read) return null;
  return (
    <button type="button" onClick={() => setAnswer("pressed")}>
      Answer {answer}
    </button>
  );
}

test("findBy returns once effects have run, so a late one does not undo a press", async () => {
  render(<Page />);
  fireEvent.click(await screen.findByRole("button"));
  assert.equal(screen.getByRole("button").textContent, "Answer pressed");
});

test("waitFor does too", async () => {
  render(<Page />);
  await waitFor(() => assert.ok(screen.queryByRole("button")));
  fireEvent.click(screen.getByRole("button"));
  assert.equal(screen.getByRole("button").textContent, "Answer pressed");
});
