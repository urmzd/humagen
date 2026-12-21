import { defaultCopy } from "@humagen/components";
import { follow } from "./cards.tsx";
import { PLACE_ICONS } from "./placeIcons.tsx";
import { href, type Route } from "./route.ts";
import { phonePlaces, placeOf } from "./workspace-navigation.ts";

/**
 * A phone's places along the bottom edge, in reach of a thumb: the sidebar's
 * own, by the same names and permissions, with sessions first. One mark
 * each, the place open now on a filled pill. It stands aside while the
 * keyboard is up (styles.css), so the composer sits on the keys.
 */
export function PhoneTabs({
  route,
  go,
  can,
  inboxCount,
}: {
  route: Route;
  go: (route: Route) => void;
  can: (permission: string) => boolean;
  inboxCount: number;
}) {
  const places = phonePlaces(can);
  if (places.length < 2) return null;
  const here = placeOf(route);
  return (
    <nav aria-label={defaultCopy.navigation.places} data-phone-tabs className="humagen-phone-tabs">
      {places.map((place) => {
        const Mark = PLACE_ICONS[place.id];
        const count = place.id === "inbox" ? inboxCount : 0;
        return (
          <a
            key={place.id}
            href={href(place.route)}
            aria-label={
              count > 0 ? defaultCopy.navigation.waiting(place.label, count) : place.label
            }
            // Open on its own page it is this page; inside one of its records, only the place it is in.
            aria-current={
              here !== place.id ? undefined : href(route) === href(place.route) ? "page" : "true"
            }
            onClick={(event) => follow(event, () => go(place.route))}
          >
            <span className="relative">
              <Mark size={22} />
              {count > 0 && <span aria-hidden data-dot />}
            </span>
          </a>
        );
      })}
    </nav>
  );
}
