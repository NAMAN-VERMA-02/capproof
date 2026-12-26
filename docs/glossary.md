# Glossary

This glossary explains terms used when turning infrastructure plans into capacity evidence. It helps reviewers check whether a planned change fits within known limits before it is applied.

## Terms

**Capacity**
The amount of a resource that is available or can be used, such as compute, storage, requests or network throughput.

**Evidence**
A record that supports a review decision. Capacity evidence should show the inputs, limits and result so another reviewer can repeat the check.

**Forecast**
An estimate of future demand or usage. A forecast is only as useful as the assumptions recorded with it.

**Headroom**
The spare capacity left after expected demand is counted. Low headroom means a small increase may hit a limit.

**Limit**
A maximum allowed value for a resource or request rate. Limits may come from a cloud provider, a service design or an internal policy.

**Plan**
A preview of infrastructure changes, such as a Terraform plan. Reviewers use the plan to see what would be created, changed or removed.

**Quota**
An allocated allowance for a resource in an account, project or region. A quota increase may need approval before a deployment can proceed.

**Region**
A provider location where resources run. Capacity and quotas often differ by region.

**Resource**
An infrastructure object or unit counted by the plan, such as an instance, bucket, queue or database.

**Saturation**
The point where demand approaches or reaches available capacity, often causing queues, throttling or failures.

**Throttling**
Rejecting or slowing requests when a rate or capacity limit is reached.

**Utilisation**
How much of the available capacity is in use, often shown as a percentage.

## Review notes

Record the region, quota, expected demand and headroom for each important resource. If evidence depends on a forecast, state the period and assumptions used.
