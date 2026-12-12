import type { RouteObject } from "react-router"
import { Fragment } from "react/jsx-runtime"

const cfZeroTrustRoutes: RouteObject[] = [
  {
    index: true,
    lazy: () =>
      import("./pages").then((module) => ({
        Component: module.default,
      })),
    hydrateFallbackElement: <Fragment />,
  },
]

export default cfZeroTrustRoutes
