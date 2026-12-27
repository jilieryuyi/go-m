- [P10-3950k — Classify terminal/completed-Close overlap and finish Group retry evidence](docs/DEVELOPMENT_PLAN.md)
- [P10-3950e — Classify composed FillUp Close errors by completed-child provenance](docs/DEVELOPMENT_PLAN.md)
- [P10-3944z — Prevent replay of a completed Next-published Close failure](docs/DEVELOPMENT_PLAN.md)
- [P10-3944u — Reconcile fresh FillUp terminal replay and Group retry diagnostics](docs/DEVELOPMENT_PLAN.md)
- [P10-3944n — Reconcile repeated failures against current main](docs/DEVELOPMENT_PLAN.md)
- [P10-3557 — Repair lazy projection metadata and SelectRows admission regression](docs/DEVELOPMENT_PLAN.md)
- [P10-3556 — Reconcile SelectRows predicate-admission failure against current main](docs/DEVELOPMENT_PLAN.md)
> [!WARNING]
> **Experimental Project:** This project is currently under active development and testing. It is experimental, may be unstable, and its APIs and behavior may change without notice. It is not recommended for production use.

- [P10-3554 — Reconcile Join/Filter/Projection plan order and terminal iterator causes](docs/P10-3554.md)
- [P10-2364 — Keep nested Close diagnostics retry-safe in composed Join-Distinct-Group iterators](docs/P10-2364.md)
- [P10-3189 — Repair Table schema nullability and lazy transform cleanup](docs/P10-3189.md)

- [P10-2210 — Consolidate Table iterator regression coverage and re-establish CI evidence](docs/P10-2210.md)
- [Lazy filter cancellation and retry invariant](docs/runtime-filter-cancellation-retry.md)
- [Project-filter rejection across cancellation](docs/runtime-project-filter-rejected-cancellation.md)
- [Lazy transform cancellation and retry invariant](docs/runtime-transform-cancellation-retry.md)
- [P10-2209 — Charge validated Table rows at publication](docs/P10-2209.md)
- [P10-2173 — Separate source-level test failures from runner startup failures](docs/P10-2173.md)
- [Project quality gates — mandatory test and code-quality policy](docs/QUALITY_GATES.md)\n- [P10-2164 — bound retained Join frontier signature bytes](docs/P10-2164.md)
- [P10-2163 — preserve structural validation iterator cleanup failures](docs/P10-2163.md)
- [P10-2162 — structural validation resource regressions](docs/P10-2162.md)
- [P10-2161 — budgeted structural validation work stack](docs/P10-2161.md)
- [P10-2160 — lower-allocation Record validation](docs/P10-2160.md)
- [P10-2159 — explicit-stack structural validation](docs/P10-2159.md)
- [P10-2158 — streaming structural validation](docs/P10-2158.md)
- [P10-2157 — structural column type validation](docs/P10-2157.md)
- [P10-2156 — any, unknown and null column type semantics](docs/P10-2156.md)
- [P10-2155 — End-to-end numeric temporal column conversion](docs/P10-2155.md)
- [P10-2154 — Numeric serials in Table.TransformColumnTypes](docs/P10-2154.md)
- [P10-2153 — Verify local calendar semantics when removing DateTimeZone offsets](docs/P10-2153.md)
- [P10-2150 — Validate duration arithmetic operands](docs/P10-2150.md)
- [P10-2143 — Complete DateTime and DateTimeZone.From conversion paths](docs/P10-2143.md)
- [P10-2144 — DateTimeZone.SwitchZone instant and offset conformance](docs/P10-2144.md)
- [P10-2145 — Calendar arithmetic and fixed-offset DateTimeZone semantics](docs/P10-2145.md)
- [P10-2146 — DateTimeZone equality and ordering identity](docs/P10-2146.md)
- [P10-2147 — DateTimeZone ordering across List operations](docs/P10-2147.md)
- [P10-2148 — Canonical temporal comparison](docs/P10-2148.md)
- [P10-2149 — Reject invalid temporal arithmetic operands](docs/P10-2149.md)
- [P10-2142 — Evaluation-scoped temporal conversion policy](docs/P10-2142.md)
- [P10-2141 — Context-aware DateTimeZone.From](docs/P10-2141.md)
- [P10-2140 — Deterministic local DateTimeZone resolution](docs/P10-2140.md)
- [P10-2138 — Culture-aware DateTimeZone text conversion](docs/P10-2138.md)
- [P10-2127 — Temporal format tokenization and invariant standard formats](docs/P10-2127.md)
- [P10-2126 — Culture-aware temporal names and AM/PM designators](docs/P10-2126.md)
- [P10-2125 — Temporal custom format compatibility](docs/P10-2125.md)
- [P10-2124 — M-source temporal integration tests](docs/P10-2124.md)
- [P10-2123 — Signed DateTimeZone offset component validation](docs/P10-2123.md)
- [P10-2122 — Temporal comparison and arithmetic conformance matrix](docs/P10-2122.md)
- [P10-2121 — Enforce DateTimeZone offset precision and round-trip invariants](docs/P10-2121.md)
- [P10-2120 — Freeze DateTimeZone offsets and isolate values from DST rules](docs/P10-2120.md)
- [P10-2119 — Preserve temporal kinds in month and year boundaries](docs/P10-2119.md)
- [P10-2118 — Preserve temporal kinds in calendar arithmetic](docs/P10-2118.md)
- [P10-2117 — Week, quarter, and day boundaries](docs/P10-2117.md)
- [P10-2116 — Temporal component accessors and timezone conversion](docs/P10-2116.md)
- [P10-2115 — Temporal record conversions](docs/P10-2115.md)
- [P10-2114 — Date period boundaries, week numbers, and quarter arithmetic](docs/P10-2114.md)
- [P10-2113 — Date records and calendar components](docs/P10-2113.md)
- [P10-2112 — Numeric Date and DateTime serial conversion](docs/P10-2112.md)
- [P10-2111 — Numeric Time.From conversion](docs/P10-2111.md)
- [P10-2110 — Duration text validation and formatting](docs/P10-2110.md)
- [P10-2109 — Time.Add and time-of-day arithmetic](docs/P10-2109.md)
- [P10-2108 — Temporal compatibility completion plan](docs/P10-2108.md)
- [P10-2095 — Duplicate-heavy and deeply nested Record composition](docs/P10-2095.md)
- [P10-2094 — Independent large Record merge oracle](docs/P10-2094.md)
- [P10-2093 — Deterministic randomized Record merge parity](docs/P10-2093.md)
- [P10-2092 — Indexed Record bitmap boundaries and merge benchmarks](docs/P10-2092.md)
- [P10-2091 — Differential verification of Record merge paths](docs/P10-2091.md)
- [P10-2090 — Repair Record merge comparator source formatting](docs/P10-2090.md)
- [P10-2089 — Add an allocation-free lookup path for tiny Record merges](docs/P10-2089.md)
- [P10-2088 — Pack Record merge match flags into a bitset](docs/P10-2088.md)
- [P10-2087 — Use generic sorting for Record merge plans](docs/P10-2087.md)
- [P10-2086 — Remove repeated lookups from Record merge emission](docs/P10-2086.md)
- [P10-2085 — Reduce Record merge indexing allocations](docs/P10-2085.md)
- [P10-2084 — Fast paths for atomic type merges](docs/P10-2084.md)
- [P10-2083 — Incremental inference budget hardening](docs/P10-2083.md)
- [P10-2082 — Bound the type-merge estimator itself](docs/P10-2082.md)
- [P10-2081 — Computational work budgets for type composition](docs/P10-2081.md)
- [P10-2080 — Budget structural type merges during runtime inference](docs/P10-2080.md)
- [P10-2079 — Account for Type.ForFunction output signature allocation](docs/P10-2079.md)
- [P10-2078 — Budget Type.ForRecord and Type.ForFunction descriptors](docs/P10-2078.md)
- [P10-2077 — Stream Type.ForValue list inference](docs/P10-2077.md)
- [P10-2076 — Budget Type.ForValue record and table inference](docs/P10-2076.md)
- [P10-2075 — Type.ForValue opaque and annotated value coverage](docs/P10-2075.md)
- [P10-2074 — Metadata across every runtime value kind](docs/P10-2074.md)
- [P10-2073 — Metadata compatibility and evaluation-context propagation](docs/P10-2073.md)
- [P10-2072 — Implement metadata record merge semantics](docs/P10-2072.md)
- [P10-2071 — Apply Section and member attributes as runtime metadata](docs/P10-2071.md)
- [P10-2070 — Associate lazy failures with section-member identity](docs/P10-2070.md)
- [P10-2069 — Enforce section-document name uniqueness](docs/P10-2069.md)
- [P10-2069 — Enforce section-document name uniqueness](docs/P10-2069.md)
- [P10-2068 — Harden shared Table iterator cleanup](docs/P10-2068.md)
- [P10-2067 — Contain Equality cleanup-state probe panics](docs/P10-2067.md)
- [P10-2065 — Deduplicate freshly wrapped cleanup causes](docs/P10-2065.md)
- [P10-2064 — Terminal Equality cleanup recovery](docs/P10-2064.md)
- [P10-2063 — Deduplicate terminal Equality cleanup errors](docs/P10-2063.md)
- [P10-2062 — Staggered Equality cursor cleanup ownership](docs/P10-2062.md)
- [P10-2061 — Equality cancellation after reservation transfer](docs/P10-2061.md)
- [P10-2060 — Equality retained-budget transfer retry](docs/P10-2060.md)
- [P10-2059 — Retry after a partial Table iterator open](docs/P10-2059.md)
- [P10-2058 — Preserve buffered Table equality rows across transient peer errors](docs/P10-2058.md)
- [P10-2057 — Nested generated Table equality short-circuit cleanup](docs/P10-2057.md)
- [P10-2056 — Restore actionable CI evidence before interpreting failures](docs/P10-2056.md)
- [P10-2046 — Equality cleanup staggered child recovery](docs/P10-2046.md)
- [P10-2045 — Terminal Equality cleanup retry diagnostics](docs/P10-2045.md)
- [P10-2044 — Equality iterator factory cleanup ownership](docs/P10-2044.md)
- [P10-2043 — Equality reservation transfer failure recovery](docs/P10-2043.md)
- [P10-2042 — Preserve equality table cursors on completion cleanup failure](docs/P10-2042.md)
- [P10-2041 — Equality frame accounting errors and nested error depth](docs/P10-2041.md)
- [P10-2040 — Equality cleanup retries every nested child independently](docs/P10-2040.md)
- [P10-2039 — Preserve terminal execution errors across cleanup retries](docs/P10-2039.md)
- [P10-2038 — Retain nested cleanup ownership across repeated failures](docs/P10-2038.md)
- [P10-2037 — Preserve partial cleanup success across Group/Join levels](docs/P10-2037.md)
- [P10-2036 — Preserve multiple failures across three-level Group/Join cleanup](docs/P10-2036.md)
- [P10-2032 — Group nested equality cleanup retry](docs/P10-2032.md)
- [P10-2033 — Propagate nested equality cleanup ownership through Join](docs/P10-2033.md)
- [P10-2034 — Verify nested Group-to-Join cleanup retry](docs/P10-2034.md)
- [P10-2035 — Three-level nested cleanup retry](docs/P10-2035.md)
- [P10-2031 — Retry nested equality cursor cleanup](docs/P10-2031.md)
- [P10-2030 — Join probe and iterator factory panic boundaries](docs/P10-2030.md)
- [P10-2029 — Contain panic at Table.TransformRows iterator boundary](docs/P10-2029.md)
- [P10-2028 — Extend iterator panic containment to fused and transform wrappers](docs/P10-2028.md)
- [P10-2027 — Table.Combine contains source iterator panics](docs/P10-2027.md)
- [P10-2026 — Table.Combine intermediate-input EOF cleanup retry](docs/P10-2026.md)
- [P10-2025 — Table.Combine EOF 清理重试与终止状态隔离](docs/P10-2025.md)
- [P10-2024 — ExpandListColumn 的 Group EOF 清理错误分类](docs/P10-2024.md)
- [P10-2023 — Expand 外层 EOF 清理错误分类](docs/P10-2023.md)
- [P10-2022 — Nested EOF cleanup retry across Expand, Group, and Distinct](docs/P10-2022.md)
- [P10-2021 — ExpandTableColumn multi-owner cleanup retry](docs/P10-2021.md)
- [P10-2020 — ExpandTableColumn pending cleanup error propagation](docs/P10-2020.md)
- [P10-2019 — Table.Combine child cleanup ownership](docs/P10-2019.md)
- [P10-2018 — Independent recovery of nested iterator cleanup obligations](docs/P10-2018.md)
- [P10-2017 — Complete iterator failure cleanup propagation audit](docs/P10-2017.md)
- [P10-2016 — Preserve retryable cleanup errors in iterator failure paths](docs/P10-2016.md)
- [P10-1982 — Preserve distinct cleanup causes](docs/P10-1982.md)
- [P10-1981 — Wrapped cleanup cause deduplication](docs/P10-1981.md)
- [P10-1980 — Deduplicate repeated iterator cleanup diagnostics](docs/P10-1980.md)
- [P10-1979 — Join probe EOF cleanup ownership](docs/P10-1979.md)
- [P10-1978 — Cross-operator cleanup ownership propagation](docs/P10-1978.md)
- [P10-1977 — Nested EOF cleanup error separation](docs/P10-1977.md)
- [P10-1976 — ExpandTableColumn child Close retry ownership](docs/P10-1976.md)
- [P10-1975 — ExpandTableColumn EOF cleanup separation](docs/P10-1975.md)
- [P10-1974 — Streaming Join EOF cleanup separation](docs/P10-1974.md)
- [P10-1973 — Separate Group execution failures from cleanup diagnostics](docs/P10-1973.md)
- [P10-1972 — Keep EOF cleanup diagnostics out of terminal operation state](docs/P10-1972.md)
- [P10-1923 — Resource-budget lock benchmarks and CI runner diagnosis](docs/P10-1923.md)
- [P10-1922 — Atomic combined resource reservations](docs/P10-1922.md)
- [P10-1921 — Callback budget arithmetic boundary coverage](docs/P10-1921.md)
- [P10-1920 — Callback overhead baselines and concurrent admission](docs/P10-1920.md)
- [P10-1919 — M callback cancellation and tuple-width benchmarks](docs/P10-1919.md)
- [P10-1918 — Cancellation at the budgeted callback boundary](docs/P10-1918.md)
- [P10-1917 — Callback hot-path benchmarks](docs/P10-1917.md)
- [P10-1916 — Unified callback tuple budget admission](docs/P10-1916.md)
- [P10-1915 — Three-argument M callback failure accounting](docs/P10-1915.md)
- [P10-1914 — Three-argument callback failure accounting](docs/P10-1914.md)
- [P10-1913 — Callback failure accounting and panic boundaries](docs/P10-1913.md)
- [P10-1912 — M callback budget parity and comparer error chains](docs/P10-1912.md)
- [P10-1911 — Shared comparer budget admission contract](docs/P10-1911.md)
- [P10-1910 — Distinct comparer budget admission and retry](docs/P10-1910.md)
- [P10-1909 — Unify Distinct comparer invocation](docs/P10-1909.md)
- [P10-1908 — Contain panics in lazy table callbacks](docs/P10-1908.md)
- [P10-1907 — Contain panics from table aggregation callbacks](docs/P10-1907.md)
- [P10-1906 — Contain panics from Join and Sort comparers](docs/P10-1906.md)
- [P10-1905 — Contain panics from Table.Group comparers](docs/P10-1905.md)
- [P10-1904 — Contain panics from Distinct comparer callbacks](docs/P10-1904.md)
- [P10-1903 — Distinct comparer checkpoint across cancellation and budget handoff](docs/P10-1903.md)
- [P10-1902 — Exact source-consumption frontier after cancellation](docs/P10-1902.md)
- [P10-1901 — Cancellation and byte-budget failure in a composed pipeline](docs/P10-1901.md)
- [P10-1900 — Repeated cancellation across Join, Distinct, and streaming Group](docs/P10-1900.md)
- [P10-1899 — Partial nested Group budget handoff recovery](docs/P10-1899.md)
- [P10-1898 — Nested Group retained-budget transfer](docs/P10-1898.md)
- [P10-1897 — Nested Group cancellation followed by early Close](docs/P10-1897.md)
- [P10-1896 — Three-level Group early-close lifecycle](docs/P10-1896.md)
- [P10-1895 — Group iterator close ownership and retained-key accounting](docs/P10-1895.md)
- [P10-1894 — CI failure observability audit for nested Group recovery](docs/P10-1894.md)
- [P10-1893 — Repeated cancellation across nested Group stages](docs/P10-1893.md)
- [P10-1892 — Nested Group pipeline cancellation recovery](docs/P10-1892.md)
- [P10-1891 — SelectRows → Group → SelectRows cancellation recovery](docs/P10-1891.md)
- [P10-1890 — SelectRows to Group cancellation recovery](docs/P10-1890.md)
- [P10-1889 — SelectRows recovery over nested Expand](docs/P10-1889.md)
- [P10-1888 — Nested Expand budget and cancellation recovery](docs/P10-1888.md)
- [P10-1887 — Nested Expand leaf cancellation ownership](docs/P10-1887.md)
- [P10-1886 — Nested Expand cleanup failure propagation](docs/P10-1886.md)
- [P10-1885 — Expand transient nested failure ownership](docs/P10-1885.md)
- [P10-1884 — Expand outer EOF cleanup replay](docs/P10-1884.md)
- [P10-1883 — Seeded Expand terminal lifecycle sequence](docs/P10-1883.md)
- [P10-1882 — Mixed failures across Expand-owned iterators](docs/P10-1882.md)
- [P10-1881 — Nested iterator wrapper error propagation](docs/P10-1881.md)
- [P10-1880 — EOF and panic-boundary lifecycle consistency](docs/P10-1880.md)
- [P10-1879 — Consistent terminal-error replay across iterator wrappers](docs/P10-1879.md)
- [P10-1878 — Expand repeated Close replays the terminal result](docs/P10-1878.md)
- [P10-1877 — Nested Expand implicit cleanup failures](docs/P10-1877.md)
- [P10-1876 — Nested Expand close ownership and error replay](docs/P10-1876.md)
- [P10-1875 — Repeated Nested Expand budget failures remain retryable](docs/P10-1875.md)
- [P10-1874 — Concurrent Nested Expand byte-budget failure isolation](docs/P10-1874.md)
- [P10-1854 — Restore ReorderFields request-order semantics](docs/P10-1854.md)
- [P10-1853 — Pair ReorderFields destinations with lazy fields](docs/P10-1853.md)
- [P10-1852 — Reuse ReorderFields name index](docs/P10-1852.md)
- [P10-1851 — Case-sensitive RenameFields collision verification](docs/P10-1851.md)
- [P10-1850 — Randomized RenameFields missing-policy differential coverage](docs/P10-1850.md)
- [P10-1849 — Reuse RenameFields name index for collision validation](docs/P10-1849.md)
- [P10-1848 — Unified Record.TransformFields name index](docs/P10-1848.md)
- [P10-1847 — Improve large Record.ReorderFields complexity and cancellation responsiveness](docs/P10-1847.md)
- [P10-1846 — Atomically reserve RemoveFields and SelectFields workspaces](docs/P10-1846.md)
- [P10-1845 — Preflight SelectFields output before constructing the result](docs/P10-1845.md)
- [P10-1844 — Atomically reserve RenameFields pair-processing workspaces](docs/P10-1844.md)
- [P10-1843 — Atomically reserve RenameFields output and validation workspaces](docs/P10-1843.md)
- [P10-1842 — Reserve RenameFields validation workspace before output construction](docs/P10-1842.md)
- [P10-1841 — Atomic RenameFields pair-value budgeting](docs/P10-1841.md)
- [P10-1840 — Mid-operation cancellation and Record policy edge cases](docs/P10-1840.md)
- [P10-1839 — Concurrent lazy reads and Record shape benchmarks](docs/P10-1839.md)
- [P10-1838 — Randomized differential coverage for Record shape operations](docs/P10-1838.md)
- [P10-1837 — Randomized and high-cardinality RenameFields verification](docs/P10-1837.md)
- [P10-1836 — Validate Record shape context handling](docs/P10-1836.md)
- [P10-1835 — Budget Record shape lookup structures and propagate cancellation](docs/P10-1835.md)
- [P10-1834 — Reserve Record.RenameFields UseNull growth atomically](docs/P10-1834.md)
- [P10-1833 — Reserve SelectFields UseNull output growth atomically](docs/P10-1833.md)
- [P10-1832 — Account for Record.SelectFields UseNull growth](docs/P10-1832.md)
- [P10-1831 — Account for Record.RenameFields UseNull growth](docs/P10-1831.md)
- [P10-1830 — Budget Record.FieldNames output materialization](docs/P10-1830.md)
- [P10-1828 — List.Accumulate lifecycle and budget fix](docs/P10-1828.md)
- [P10-1827 — Close short-circuit boolean list iterators](docs/P10-1827.md)
- [P10-1826 — Pin the journal parent across path replacement](docs/P10-1826.md)
- [P10-1825 — Walk journal paths through no-follow directory descriptors](docs/P10-1825.md)
- [P10-1824 — Reject special journal paths without blocking](docs/P10-1824.md)
- [P10-1823 — Journal descriptor creation and inheritance guarantees](docs/P10-1823.md)
- [P10-1822 — No-follow journal descriptor opens](docs/P10-1822.md)
- [P10-1821 — Deterministic journal path-replacement races](docs/P10-1821.md)
- [P10-1820 — Journal path identity and replacement boundaries](docs/P10-1820.md)
- [P10-1819 — Multi-instance, multi-workload maintenance stress](docs/P10-1819.md)
- [P10-1818 — Deterministic randomized Journal state machine](docs/P10-1818.md)
- [P10-1816 — Recovery and concurrent multi-workload AppendBatch](docs/P10-1816.md)
- [P10-1817 — Recovery and concurrent compaction](docs/P10-1817.md)
- [P10-1815 — Multi-workload refresh after recovery directory-sync failure](docs/P10-1815.md)
- [P10-1814 — Multi-workload refresh after post-rename compaction failure](docs/P10-1814.md)
- [P10-1813 — Concurrent compaction and append across workloads](docs/P10-1813.md)
- [P10-1812 — Concurrent stale batch appends across workloads](docs/P10-1812.md)
- [P10-1811 — Multi-workload recovery after process death mid-append](docs/P10-1811.md)
- [P10-1810 — Multi-workload recovery after post-rename process death](docs/P10-1810.md)
- [P10-1809 — Cross-process multi-workload journal lifecycle](docs/P10-1809.md)
- [P10-1808 — Independent multi-workload compaction across restart](docs/P10-1808.md)
- [P10-1807 — Process death after atomic compaction rename](docs/P10-1807.md)
- [P10-1806 — Cross-process recovery, append, and compaction lifecycle](docs/P10-1806.md)
- [P10-1805 — Cross-process recovery, append, and snapshot lifecycle](docs/P10-1805.md)
- [P10-1804 — Idempotent recovery durability-barrier retries](docs/P10-1804.md)
- [P10-1803 — Cross-process fail-closed after recovery failure](docs/P10-1803.md)
- [P10-1802 — Reject batch append after unrecoverable journal tail](docs/P10-1802.md)
- [P10-1781 — Snapshot waits for cross-instance recovery](docs/P10-1781.md)
- [P10-1780 — Concurrent snapshots during multi-workload appends](docs/P10-1780.md)
- [P10-1779 — Append refresh after recovery sync failure](docs/P10-1779.md)
- [P10-1778 — Concurrent recovery across instances](docs/P10-1778.md)
- [P10-1777 — Append and recovery serialization](docs/P10-1777.md)
- [P10-1776 — Concurrent exact batch retries](docs/P10-1776.md)
- [P10-1775 — Append sync and close failure semantics](docs/P10-1775.md)
- [P10-1774 — Recovery durability failure and retry semantics](docs/P10-1774.md)
- [P10-1773 — Rollback failure recovery at the repository boundary](docs/P10-1773.md)
- [P10-1772 — Repository-level batch rollback and ordering guarantees](docs/P10-1772.md)
- [P10-1771 — Single-lock publication for durable decision batches](docs/P10-1771.md)
- [P10-1770 — Bounded batch append and delta-index staging](docs/P10-1770.md)
- [P10-1769 — Batched Join decision journal append](docs/P10-1769.md)
- [P10-1768 — Per-workload validation indexes](docs/P10-1768.md)
- [P10-1767 — Remove full index cloning from file-backed Append](docs/P10-1767.md)
- [P10-1766 — Reuse the append descriptor for cache metadata](docs/P10-1766.md)
- [P10-1765 — Keep the journal cache metadata current after writes](docs/P10-1765.md)
- [P10-1764 — Enforce regular-file identity for decision journals](docs/P10-1764.md)
- [P10-1763 — Verify bounded recovery scan chunk boundaries](docs/P10-1763.md)
- [P10-1762 — Restore bounded recovery scanner compilation](docs/P10-1762.md)
- [P10-1717 — End-to-end execution feedback re-enters adaptive Join optimization](docs/P10-1717.md)
- [P10-1715 — Real optimizer-to-pipeline execution integration](docs/P10-1715.md)
- [P10-1714 — End-to-end Join Frontier retention differential](docs/P10-1714.md)
- [P10-1713 — Randomized bounded signature-cache policy differential](docs/P10-1713.md)
- [P10-1712 — Randomized source-index signature cache lifecycle](docs/P10-1712.md)
- [P10-1711 — Source-index signature cache access-pattern benchmark](docs/P10-1711.md)
- [P10-1710 — Randomized signature workspace differential coverage](docs/P10-1710.md)
- [P10-1709 — Signature workspace shape matrix](docs/P10-1709.md)
- [P10-1708 — Cache sizing benchmark audit](docs/P10-1708.md)
- [P10-1707 — Discarded-cache capacity benchmarks](docs/P10-1707.md)
- [P10-1706 — Duplicate-safe discarded-cache sizing](docs/P10-1706.md)
- [P10-1705 — Pre-size the bounded discarded-signature cache](docs/P10-1705.md)
- [P10-1704 — Randomized discarded-signature FIFO differential](docs/P10-1704.md)
- [P10-1703 — Maximum-capacity discarded-signature FIFO stress](docs/P10-1703.md)
- [P10-1702 — Overflow-safe discarded-signature cache sizing](docs/P10-1702.md)
- [P10-1701 — CI runner recovery and validation gate](docs/P10-1701.md)
- [P10-1697 — Discarded Signature FIFO eviction stress](docs/P10-1697.md)
- [P10-1700 — Nullable Record.FieldOrDefault semantics](docs/P10-1700.md)
- [P10-1698 — Discarded Signature cache capacity bounds](docs/P10-1698.md)
- [P10-1699 — Isolated Discarded Signature FIFO lifecycle](docs/P10-1699.md)
- [P10-1696 — Bounded Signature Cache differential stress](docs/P10-1696.md)
- [P10-1695 — Single-pass Signature distribution sizing](docs/P10-1695.md)
- [P10-1694 — Signature workspace oversized-scratch lifecycle](docs/P10-1694.md)
- [P10-1693 — Reservation benchmark across Signature duplicate spreads](docs/P10-1693.md)
- [P10-1692 — Differential verification of precomputed Signature spreads](docs/P10-1692.md)
- [P10-1691 — Signature deduplication pressure benchmark](docs/P10-1691.md)
- [P10-1690 — Remove small Winner index materialization](docs/P10-1690.md)
- [P10-1689 — NDV / Skew overlap benchmark matrix](docs/P10-1689.md)
- [P10-1688 — Shared sparse Winner membership](docs/P10-1688.md)
- [P10-1687 — Ranked versus state-backed reservation baselines](docs/P10-1687.md)
- [P10-1686 — Precomputed signature fast path](docs/P10-1686.md)
- [P10-1685 — Winner signature cache promotion and mixed-statistics coverage](docs/P10-1685.md)
- [P10-1684 — Reservation winner overlap profiling](docs/P10-1684.md)
- [P10-1683 — Signature-cache policy verification](docs/P10-1683.md)
- [P10-1682 — Repeated-scan signature-cache benchmark](docs/P10-1682.md)
- [P10-1681 — Bounded signature-cache policy](docs/P10-1681.md)
- [P10-1680 — Capacity estimator error audit and adoption gate](docs/P10-1680.md)
- [P10-1679 — Mixed-evidence end-to-end Join optimizer regressions](docs/P10-1679.md)
- [P10-1678 — Promotion memory and GC lifecycle benchmarks](docs/P10-1678.md)
- [P10-1677 — High-cardinality and hash-skew stress coverage](docs/P10-1677.md)
- [P10-1676 — Deterministic sampled capacity estimation](docs/P10-1676.md)
- [P10-1675 — End-to-end mixed-evidence promotion benchmark](docs/P10-1675.md)
- [P10-1674 — Promotion capacity strategy benchmark](docs/P10-1674.md)
- [P10-1673 — Promotion overlap winner correctness](docs/P10-1673.md)
- [P10-1672 — NDV-to-histogram promotion overlap](docs/P10-1672.md)
- [P10-1671 — Reservation winner-map capacity strategy benchmarks](docs/P10-1671.md)
- [P10-1670 — Join reservation key-overlap sweep](docs/P10-1670.md)
- [P10-1669 — Disjoint equality-key cardinality growth](docs/P10-1669.md)
- [P10-1668 — Sparse histogram winner permutation coverage](docs/P10-1668.md)
- [P10-1667 — High-cardinality mixed-evidence benchmark](docs/P10-1667.md)
- [P10-1666 — Mixed-evidence winner permutation stability](docs/P10-1666.md)
- [P10-1665 — Partial per-key histogram evidence promotion](docs/P10-1665.md)
- [P10-1664 — Mixed reservation evidence promotion correctness](docs/P10-1664.md)
- [P10-1663 — Reservation evidence fixture boundary coverage](docs/P10-1663.md)
- [P10-1662 — Validate paired reservation evidence benchmark fixtures](docs/P10-1662.md)
- [P10-1661 — Reservation evidence-mode benchmarks](docs/P10-1661.md)
- [P10-1660 — NDV-only high-key-cardinality stress coverage](docs/P10-1660.md)
- [P10-1659 — Compact NDV-only Join reservation winners](docs/P10-1659.md)
- [P10-1658 — Very-large Join reservation candidate stress coverage](docs/P10-1658.md)
- [P10-1657 — Reuse the first Join reservation scan record](docs/P10-1657.md)
- [P10-1656 — Unify Join reservation signature lookup](docs/P10-1656.md)
- [P10-1655 — Inline cache for sparse Join reservation signatures](docs/P10-1655.md)
- [P10-1654 — Remove obsolete Join uniform-winner helper](docs/P10-1654.md)
- [P10-1653 — Remove redundant Join winner deduplication](docs/P10-1653.md)
- [P10-1652 — Deduplicate winner indexes during shared Join scan](docs/P10-1652.md)
- [P10-1630 — Reservation winner-overlap benchmark](docs/P10-1630.md)
- [P10-1629 — Isolate Skew Winner numerator reuse](docs/P10-1629.md)
- [P10-1628 — Cache exact Skew Reservation numerators](docs/P10-1628.md)
- [P10-1627 — Reused-workspace reservation permutation coverage](docs/P10-1627.md)
- [P10-1626 — Reservation winner signature benchmark](docs/P10-1626.md)
- [P10-1625 — Memoize sparse reservation-winner signatures](docs/P10-1625.md)
- [P10-1624 — Signature workspace lifecycle benchmark](docs/P10-1624.md)
- [P10-1623 — Verify permutation invariance with reused signature workspace](docs/P10-1623.md)
- [P10-1622 — Benchmark bounded Join frontier retention at scale](docs/P10-1622.md)
- [P10-1621 — Verify Top-K retention across deterministic permutations](docs/P10-1621.md)
- [P10-1620 — Differentially verify Top-K and baseline retention](docs/P10-1620.md)
- [P10-1619 — Strengthen baseline reservation semantic invariants](docs/P10-1619.md)
- [P10-1618 — Benchmark the production retention pipeline end to end](docs/P10-1618.md)
- [P10-1617 — Benchmark reservation lifecycle with baseline protection](docs/P10-1617.md)
- [P10-1616 — Measure full setup-to-reservation amortization](docs/P10-1616.md)
- [P10-1615 — Lock eviction strategy equivalence to a linear event oracle](docs/P10-1615.md)
- [P10-1614 — Compare indexed-heap and linear-scan eviction strategies](docs/P10-1614.md)
- [P10-1613 — Separate eviction-heap operation cost benchmarks](docs/P10-1613.md)
- [P10-1612 — Mixed-removal scale and ratio benchmark matrix](docs/P10-1612.md)
- [P10-1611 — Isolate indexed-heap churn benchmark costs](docs/P10-1611.md)
- [P10-1610 — Release removed Heap backing references](docs/P10-1610.md)
- [P10-1609 — Right-sized eviction heap storage](docs/P10-1609.md)
- [P10-1608 — Indexed heap hole-sift and root eviction](docs/P10-1608.md)
- [P10-1607 — Direct comparator path for frontier eviction heap](docs/P10-1607.md)
- [P10-1606 — Frontier eviction heap benchmark coverage](docs/P10-1606.md)
- [P10-1605 — Reduce repeated stable-rank reads](docs/P10-1605.md)
- [P10-1604 — Remove redundant stable-rank comparison work](docs/P10-1604.md)
- [P10-1603 — Lock down DP state signature identity](docs/P10-1603.md)
- [P10-1602 — Isolate Join-order identity cache lifecycle](docs/P10-1602.md)
- [P10-1601 — Verify Join-order identity encoding equivalence](docs/P10-1601.md)
- [P10-1600 — Precompute Join-order relation identity prefixes](docs/P10-1600.md)
- [P10-1599 — Size the Join-order key identity cache from metadata](docs/P10-1599.md)
- [P10-1598 — Preserve shared exact frequency distributions](docs/P10-1598.md)
- [P10-1597 — Verify Join-order statistics copy-on-write](docs/P10-1597.md)
- [P10-1596 — Retire completed Join-order DP states](docs/P10-1596.md)
- [P10-1595 — Bound prefix equality closure cache growth](docs/P10-1595.md)
- [P10-1594 — Bound equality rollback workspace retention](docs/P10-1594.md)
- [P10-1593 — Ordinary-workload reuse and retention benchmarks](docs/P10-1593.md)
- [P10-1592 — Bound retained Join signature workspace capacity](docs/P10-1592.md)
- [P10-1518 — Frontier Explain aggregate-counter validation](docs/P10-1518.md)
- [P10-1519 — Canonical Frontier Explain validation](docs/P10-1519.md)
- [P10-1560 — Reservation signature cache lifecycle and differential coverage](docs/P10-1560.md)
- [P10-1561 — Cardinality reservation candidate-scaling benchmark](docs/P10-1561.md)
- [P10-1562 — Reservation signature workspace reuse benchmark](docs/P10-1562.md)
- [P10-1563 — Adaptive bounded signature reuse](docs/P10-1563.md)
- [P10-1564 — Cache per-key cardinality winner metrics](docs/P10-1564.md)
- [P10-1565 — Remove redundant signature-index caching](docs/P10-1565.md)
- [P10-1566 — Reuse scanned candidates in reservation tie-breaks](docs/P10-1566.md)
- [P10-1567 — Memoize signatures across reservation tie dimensions](docs/P10-1567.md)
- [P10-1568 — Compact per-key reservation winner metadata](docs/P10-1568.md)
- [P10-1569 — Size reservation winner map from joinable keys](docs/P10-1569.md)
- [P10-1521 — Frontier lineage accumulated-work invariants](docs/P10-1521.md)
- [P10-1517 — Generated signal-retention regret benchmark](docs/P10-1517.md)
- [P10-1516 — Generated frontier signal-allocation oracle](docs/P10-1516.md)
- [P10-1515 — Frontier budget diagnostics consistency matrix](docs/P10-1515.md)
- [P10-1514 — End-to-end frontier capacity cost/regret benchmark](docs/P10-1514.md)
- [P10-1513 — Generated Join graph regret against exhaustive oracle](docs/P10-1513.md)
- [P10-1512 — FIFO eviction heap versus sorted oracle benchmark](docs/P10-1512.md)
- [P10-1511 — Randomized Catalog lifecycle model](docs/P10-1511.md)
- [P10-1510 — FIFO refresh semantics and eviction planner differential](docs/P10-1510.md)
- [P10-1509 — Atomic publication at catalog counter exhaustion](docs/P10-1509.md)
- [P10-1508 — Replacement, invalidation and eviction races](docs/P10-1508.md)
- [P10-1507 — Atomic batch publication under concurrent readers](docs/P10-1507.md)
- [P10-1506 — Randomized catalog batch differential against row-level rebuild](docs/P10-1506.md)
- [P10-1505 — Randomized delta differential against full rebuild](docs/P10-1505.md)
- [P10-1505 — Randomized delta differential against full rebuild](docs/P10-1505.md)
- [P10-1504 — Ordered delta batch failure atomicity](docs/P10-1504.md)
- [P10-1503 — Public no-op statistics delta fast path](docs/P10-1503.md)
- [P10-1502 — Empty pending histogram finalization](docs/P10-1502.md)
- [P10-1501 — Fully canceled histogram delta fast path](docs/P10-1501.md)
- [P10-1500 — No-op histogram merge fast path](docs/P10-1500.md)
- [P10-1489 — Skip redundant histogram sorting](docs/P10-1489.md)
- [P10-1488 — Standard-library sorting and histogram ownership](docs/P10-1488.md)
- [P10-1487 — High-cardinality histogram merge benchmark](docs/P10-1487.md)
- [P10-1486 — Single-allocation frequency histogram merge](docs/P10-1486.md)
- [P10-1485 — Reusable histogram delta scratch buffers](docs/P10-1485.md)
- [P10-1484 — Reusable copy-on-write workspace for ordered delta batches](docs/P10-1484.md)
- [P10-1483 — Differential verification and benchmark coverage for ordered delta batches](docs/P10-1483.md)
- [P10-1482 — Concurrent-writer guarantees for atomic delta batches](docs/P10-1482.md)
- [P10-1481 — Atomic publication of ordered Join statistics delta batches](docs/P10-1481.md)
- [P10-1480 — Zero-copy publication for no-op Join statistics deltas](docs/P10-1480.md)
- [P10-1468 — Join statistics payload accounting](docs/P10-1468.md)
- [P10-1467 — Transactional snapshot eviction and lifecycle accounting](docs/P10-1467.md)
- [P10-1466 — Concurrent delta publication and revision fencing](docs/P10-1466.md)
- [P10-1465 — Validate statistics snapshots around delta application](docs/P10-1465.md)
- [P10-1464 — Reserved composite-key separator validation](docs/P10-1464.md)
- [P10-1463 — Incomplete frequency evidence fallback](docs/P10-1463.md)
- [P10-1462 — Exact-distribution cardinality oracle](docs/P10-1462.md)
- [P10-1461 — Large-frontier Pareto pruning benchmark](docs/P10-1461.md)
- [P10-1460 — Differential verification of optimized histogram fingerprints](docs/P10-1460.md)
- [P10-1459 — Nested histogram fingerprint invariants and scale coverage](docs/P10-1459.md)
- [P10-1448 — Sparse topology plan stability matrix](docs/P10-1448.md)\n- [P10-1436 — Remove the CSR construction cursor allocation](docs/P10-1436.md)
- [P10-1435 — Compressed predicate-pair index](docs/P10-1435.md)
- [P10-1434 — Predicate density and parallel-edge benchmark matrix](docs/P10-1434.md)
- [P10-1433 — Join transition work diagnostics](docs/P10-1433.md)
- [P10-1432 — Hybrid Join predicate edge collection](docs/P10-1432.md)
- [P10-1431 — Index Join predicates by relation pair](docs/P10-1431.md)
- [P10-1430 — Reuse prepared keys throughout Join transitions](docs/P10-1430.md)
- [P10-1429 — Prepare Join predicate keys once per optimization](docs/P10-1429.md)
- [P10-1428 — Batched equality candidate evaluation](docs/P10-1428.md)
- [P10-1427 — Reuse rollback workspace across candidate shapes](docs/P10-1427.md)
- [P10-1426 — Borrow read-only identity maps and extend scale coverage](docs/P10-1426.md)
- [P10-1425 — Stream Join stage JSON directly into SHA-256](docs/P10-1425.md)
- [P10-1424 — Generated graph differential tests and density benchmarks](docs/P10-1424.md)
- [P10-1423 — Index predicates by Join prefix activation](docs/P10-1423.md)
- [P10-1422 — Reuse Join stage fingerprint scratch buffers](docs/P10-1422.md)
- [P10-1421 — Reuse batched stage fingerprints across calibration paths](docs/P10-1421.md)
- [P10-1420 — Share preparation across Join stage fingerprints](docs/P10-1420.md)
- [P10-1419 — Reduce Join accuracy observation staging allocations](docs/P10-1419.md)
- [P10-1418 — Geometric FIFO eviction for Join accuracy tracking](docs/P10-1418.md)
- [P10-1417 — Remove big-integer allocations from Join accuracy tracking](docs/P10-1417.md)
- [P10-1416 — Benchmark Join accuracy tracker hot paths](docs/P10-1416.md)
- [P10-1355 — Exact histogram propagation across Join graph shapes](docs/P10-1355.md)
- [P10-1376 — Validate complete Join transition predicate coverage](docs/P10-1376.md)
- [P10-1377 — Validate predicate coverage throughout Join frontier ancestry](docs/P10-1377.md)
- [P10-1378 — Validate bounded Pareto dominator ancestry](docs/P10-1378.md)
- [P10-1379 — Exercise truncated Pareto dominator ancestry](docs/P10-1379.md)
- [P10-1380 — Differential-test sparse Pareto statistic domains](docs/P10-1380.md)
- [P10-1381 — Verify Pareto pruning order independence](docs/P10-1381.md)
- [P10-1382 — Lock Pareto statistics key-set semantics](docs/P10-1382.md)
- [P10-1383 — Guard fingerprint grouping against value conflation](docs/P10-1383.md)
- [P10-1384 — Validate nested fingerprint ownership and density workloads](docs/P10-1384.md)
- [P10-1385 — Expand nested fingerprint invariants and scale benchmarks](docs/P10-1385.md)
- [P10-1415 — Restore snapshots after complete stage-history pruning](docs/P10-1415.md)
- [P10-1414 — Explicitly prune obsolete Join accuracy histories](docs/P10-1414.md)
- [P10-1413 — Re-enable adaptive feedback after a statistics refresh](docs/P10-1413.md)
- [P10-1412 — Do not reuse old-statistics feedback for a new plan](docs/P10-1412.md)
- [P10-1411 — Isolate accuracy histories across statistics generations](docs/P10-1411.md)
- [P10-1410 — Zero-cardinality feedback must not bias Join plans](docs/P10-1410.md)
- [P10-1409 — Reject inconsistent accuracy-history snapshots](docs/P10-1409.md)
- [P10-1408 — Concurrent accuracy-observation safety](docs/P10-1408.md)
- [P10-1407 — Differential verification of typed Pareto sorting](docs/P10-1407.md)
- [P10-1406 — Pareto typed-sort benchmark matrix](docs/P10-1406.md)
- [P10-1405 — Typed sorting for flat Pareto groups](docs/P10-1405.md)
- [P10-1404 — Reuse Pareto summaries in production pruning](docs/P10-1404.md)
- [P10-1403 — Fingerprint exact histogram contents for Pareto rejection](docs/P10-1403.md)
- [P10-1402 — Pre-size exact frequency key indexes](docs/P10-1402.md)
- [P10-1401 — Pre-size copy-on-write join statistics maps](docs/P10-1401.md)
- [P10-1400 — Reduce temporary allocations in composite join-key validation](docs/P10-1400.md)
- [P10-1399 — Measure and tighten prefix equality closure reuse](docs/P10-1399.md)
- [P10-1398 — Reuse prefix equality closures across Pareto states](docs/P10-1398.md)
- [P10-1397 — Validate bounded frontier diagnostic accounting](docs/P10-1397.md)
- [P10-1396 — Verify planner diagnostics transparency and measure overhead](docs/P10-1396.md)
- [P10-1395 — Real planner workload benchmark](docs/P10-1395.md)
- [P10-1394 — Flat grouping allocation refinement](docs/P10-1394.md)
- [P10-1393 — Flat Pareto compatibility groups](docs/P10-1393.md)
- [P10-1392 — Fuse Pareto grouping and summary construction](docs/P10-1392.md)
- [P10-1391 — Experimental summarized batch Pareto pruning](docs/P10-1391.md)
- [P10-1390 — Validate Pareto cost estimates and benchmark complete pruning](docs/P10-1390.md)
- [P10-1389 — Measure Pareto summary amortization](docs/P10-1389.md)
- [P10-1388 — Verify summarized Pareto dominance at statistic boundaries](docs/P10-1388.md)
- [P10-1387 — Differentially verify summarized Pareto dominance](docs/P10-1387.md)
- [P10-1386 — Isolate Pareto optimizer stage costs](docs/P10-1386.md)
- [Join optimizer joint-NDV estimation](docs/join-joint-ndv-estimation.md)
- [Join statistics key-vector validation](docs/join-statistics-key-validation.md)
- [Join key-vector encoding constraints](docs/join-key-vector-encoding.md)
- [Join statistics copy-on-write invariants](docs/join-statistics-copy-on-write-invariants.md)
- [Join row-cap decision reuse and benchmark](docs/join-row-cap-decision-benchmark.md)
- [Join statistics row-cap fast path](docs/join-statistics-row-cap-fast-path.md)
- [P10-1329 — Unify measured and production Pareto grouping](docs/P10-1329.md)
- [P10-1328 — Sort Pareto candidate keys inside compatibility groups](docs/P10-1328.md)
- [P10-1327 — Separate Pareto grouping and pruning costs](docs/P10-1327.md)
- [P10-1326 — Pareto strategy benchmark matrix](docs/P10-1326.md)
- [P10-1325 — Reuse the partitioned Pareto frontier buffer](docs/P10-1325.md)
- [P10-1324 — Combine nested fingerprint and bucket counting](docs/P10-1324.md)
- [P10-1323 — Measure Pareto summary construction](docs/P10-1323.md)
- [P10-1322 — Compact incremental Pareto frontier entries](docs/P10-1322.md)
- [P10-1321 — Verify generated-shape Pareto check-order invariants](docs/P10-1321.md)
- [P10-1320 — Precompute Pareto dominance check order per candidate](docs/P10-1320.md)
- [P10-1319 — Include summary construction in Pareto benchmark comparisons](docs/P10-1319.md)
- [P10-1318 — Reuse per-candidate Pareto comparison summaries](docs/P10-1318.md)
- [P10-1310 — Pareto strategy structural cost model](docs/P10-1310.md)
- [P10-1309 — Structural Pareto cost feature vector](docs/P10-1309.md)
- [P10-1308 — Pareto compatibility group count and skew matrix](docs/P10-1308.md)
- [P10-1307 — Pareto pruning stage cost instrumentation](docs/P10-1307.md)
- [P10-1306 — Narrow and wide Pareto frontier workloads](docs/P10-1306.md)
- [P10-1305 — Pareto strategy calibration metrics and CI triage](docs/P10-1305.md)
- [P10-1304 — Pareto strategy calibration matrix](docs/P10-1304.md)
- [P10-1303 — Sampled Pareto frontier diagnostics](docs/P10-1303.md)
- [P10-1302 — Pareto pruning structural cost model](docs/P10-1302.md)
- [P10-1301 — Adaptive Pareto workload matrix](docs/P10-1301.md)
- [P10-1300 — Adaptive Pareto pruning dispatcher](docs/P10-1300.md)
- [P10-1299 — Compatibility-partitioned incremental Pareto frontier](docs/P10-1299.md)
- [P10-1298 — Incremental Pareto frontier pruning](docs/P10-1298.md)
- [P10-1297 — Branch-free Pareto dominance fast path](docs/P10-1297.md)
- [P10-1296 — Dominance-stage benchmark matrix](docs/P10-1296.md)
- [P10-1295 — Pareto dominance stage diagnostics](docs/P10-1295.md)
- [P10-1294 — Stable compatibility-group traversal](docs/P10-1294.md)
- [P10-1293 — Deterministic Pareto comparison traversal](docs/P10-1293.md)
- [P10-1292 — Adaptive Pareto pruning for small frontiers](docs/P10-1292.md)
- [P10-1291 — Verify Pareto fingerprint insertion-order independence](docs/P10-1291.md)
- [P10-1290 — Fingerprint nested statistics and compare partition strategies](docs/P10-1290.md)
- [P10-1289 — Partition Pareto states by statistics key sets](docs/P10-1289.md)
- [P10-1288 — Measure Pareto compatibility pruning](docs/P10-1288.md)
- [P10-1287 — Partition Pareto candidates by compatibility](docs/P10-1287.md)
- [P10-1286 — Remove redundant ordering work from Pareto pruning](docs/P10-1286.md)
- [P10-1285 — Pareto pruning workload benchmarks](docs/P10-1285.md)
- [P10-1284 — Generated Pareto dominance law checks](docs/P10-1284.md)
- [P10-1283 — Generated exhaustive-oracle coverage for Join DP](docs/P10-1283.md)
- [P10-1282 — Differentially execute every three-way Join order](docs/P10-1282.md)
- [P10-1281 — Exhaustively verify Join execution-stage predicate assignment](docs/P10-1281.md)
- [P10-1270 — Stratify adaptive Join budgets by topology](docs/P10-1270.md)
- [P10-1280 — Validate Join Pareto dominance as a partial order](docs/P10-1280.md)
- [P10-1279 — Require exact value-domain membership in Join Pareto dominance](docs/P10-1279.md)
- [P10-1278 — Preserve Join maximum-frequency keys outside the NDV domain](docs/P10-1278.md)
- [P10-1277 — Preserve Join estimate accuracy lineage in DP identity](docs/P10-1277.md)
- [P10-1276 — Preserve exact Join distributions in DP frontier identity](docs/P10-1276.md)
- [P10-1275 — Exact composite-key Join frequency coverage](docs/P10-1275.md)
- [P10-1274 — Exact Join hot-key frequency regression coverage](docs/P10-1274.md)
- [P10-1273 — Validate adaptive Join frontier behavior under frequency skew](docs/P10-1273.md)
- [P10-1272 — Stratify adaptive Join regret by structural graph profile](docs/P10-1272.md)
- [P10-1271 — Validate topology metrics in adaptive Join budget experiments](docs/P10-1271.md)
- [P10-1269 — Compare adaptive Join budgets across graph densities](docs/P10-1269.md)
- [P10-1268 — Quantify stage-level adaptive budget efficiency](docs/P10-1268.md)
- [P10-1267 — Stage-level adaptive Join budget outcomes](docs/P10-1267.md)
- [P10-1266 — Correlate adaptive Join expansion with per-seed plan regret](docs/P10-1266.md)
- [P10-1265 — Measure marginal value of adaptive Join frontier budgets](docs/P10-1265.md)
- [P10-1264 — Classify adaptive Join frontier boundary movement](docs/P10-1264.md)
- [P10-1263 — Compare Join frontier cutoff gaps before and after adaptation](docs/P10-1263.md)
- [P10-1262 — Measure adaptive Join frontier budget deltas](docs/P10-1262.md)
- [P10-1261 — Preserve adaptive Join frontier budget decisions in diagnostics](docs/P10-1261.md)
- [P10-1260 — Harden adaptive Join frontier budget bounds](docs/P10-1260.md)
- [P10-1259 — Bounded boundary-gap adaptive Join frontier budgeting](docs/P10-1259.md)
- [P10-1258 — Compare stage frontier policy across statistics profiles](docs/P10-1258.md)
- [P10-1257 — Evaluate stage-based Join frontier policy on seeded graphs](docs/P10-1257.md)
- [P10-1256 — Experimental per-stage Join frontier ceilings](docs/P10-1256.md)
- [P10-1255 — Compare Join frontier regret across graph topologies](docs/P10-1255.md)
- [P10-1254 — Expand Join frontier regret study across deterministic seeds](docs/P10-1254.md)
- [P10-1253 — Aggregate Join frontier retention diagnostics by DP stage](docs/P10-1253.md)
- [P10-1252 — Attribute Join frontier observations to DP subsets](docs/P10-1252.md)
- [P10-1251 — Preserve per-event Join frontier cost observations](docs/P10-1251.md)
- [P10-1250 — Compare frontier cost gaps with plan regret](docs/P10-1250.md)
- [P10-1249 — Frontier candidate cost distribution diagnostics](docs/P10-1249.md)
- [P10-1210 — Verify bounded Join frontier Top-K retention](docs/P10-1210.md)
- [P10-1209 — Benchmark Join order optimization at component scale](docs/P10-1209.md)
- [P10-1208 — Verify value-copied Join frontier candidate sources](docs/P10-1208.md)
- [P10-1207 — Pass Join frontier candidate source by value](docs/P10-1207.md)
- [P10-1206 — Remove per-call candidate-provider closures](docs/P10-1206.md)
- [P10-1205 — Generate Join frontier signatures on demand](docs/P10-1205.md)
- [P10-1204 — Reduce sparse Join discard-cache allocation](docs/P10-1204.md)
- [P10-1203 — Bound discarded Join frontier signature cache](docs/P10-1203.md)
- [P10-1202 — Cache best representatives for discarded Join frontier signatures](docs/P10-1202.md)
- [P10-1201 — Compare Join frontier relation orders in one pass](docs/P10-1201.md)
- [P10-1200 — High-cardinality Join DP frontier reference and benchmarks](docs/P10-1200.md)
- [P10-1199 — Clear only populated Join signature scratch prefixes](docs/P10-1199.md)
- [P10-1198 — Clear retained Join signature scratch references](docs/P10-1198.md)
- [P10-1197 — Skip singleton Join signature sorting scratch](docs/P10-1197.md)
- [P10-1186 — Skip heap setup when the complete frontier fits](docs/P10-1186.md)
- [P10-1185 — Reuse signature sorting scratch and broaden Join graph benchmarks](docs/P10-1185.md)
- [P10-1184 — Reduce signature allocations and scale Join planning benchmarks](docs/P10-1184.md)
- [P10-1183 — Reuse canonical signatures during Join DP frontier pruning](docs/P10-1183.md)
- [P10-1182 — Reuse Join DP frontier candidate storage](docs/P10-1182.md)
- [P10-1181 — Twelve-relation Join DP pressure coverage](docs/P10-1181.md)
- [P10-1180 — Join frontier signature and duplicate-state regression coverage](docs/P10-1180.md)
- [P10-1179 — Benchmark bounded Join DP frontier against sorted reference](docs/P10-1179.md)\n- [P10-1178 — Repair Join optimizer compile-time issues](docs/P10-1178.md)\n- [P10-1177 — Differentially verify bounded Join DP frontier retention](docs/P10-1177.md)\n- [P10-1176 — Preserve unique Join DP states during Top-K retention](docs/P10-1176.md)\n- [P10-1175 — Bound Join DP frontier ranking with a Top-K heap](docs/P10-1175.md)
- [P10-1174 — Cache signatures while ranking Join DP frontier](docs/P10-1174.md)
- [P10-1173 — Reuse Join DP signature scratch storage](docs/P10-1173.md)
- [P10-1172 — Share Join DP metric history](docs/P10-1172.md)
- [P10-1171 — Share immutable singleton Join DP statistics](docs/P10-1171.md)
- [P10-1170 — Reduce exact Join frequency-map copying](docs/P10-1170.md)
- [P10-1169 — Reduce Join DP state-signature formatting overhead](docs/P10-1169.md)
- [P10-1168 — Allocate Join DP frontier budget by actual subset coverage](docs/P10-1168.md)
- [P10-1167 — Exclude zero-weight observations from Join DP confidence aggregation](docs/P10-1167.md)
- [P10-1166 — Zero-weight Join feedback is not an applied observation](docs/P10-1166.md)
- [P10-1165 — Confidence-scaled Join DP frontier budget](docs/P10-1165.md)
- [P10-1164 — Deterministic feedback-aware DP frontier selection](docs/P10-1164.md)
- [P10-1163 — Preserve baseline paths during feedback-aware DP pruning](docs/P10-1163.md)
- [P10-1162 — Confidence-weighted Join execution feedback](docs/P10-1162.md)
- [P10-1161 — Join accuracy distribution and P95 feedback gate](docs/P10-1161.md)
- [P10-1160 — Conservative Join cardinality accuracy aggregation](docs/P10-1160.md)
- [P10-1158 — Exclusive lock owner-marker creation](docs/P10-1158.md)
- [P10-1157 — Fail-closed snapshot load path validation](docs/P10-1157.md)
- [P10-1127 — Close the optimizer-to-execution plan binding gap](docs/P10-1127.md)
- [P10-1126 — Optimizer plan binding and execution identity](docs/P10-1126.md)
- [P10-1125 — Execution snapshot plan binding](docs/P10-1125.md)
- [P10-1124 — Plan-derived Join feedback identity and ordering](docs/P10-1124.md)
- [P10-1123 — Completed Join cardinality feedback](docs/P10-1123.md)
- [P10-1123 — Completed Join cardinality feedback](docs/P10-1123.md)
- [P10-1122 — Per-node Join output cardinality telemetry](docs/P10-1122.md)
- [P10-1121 — Join operator telemetry bridge](docs/P10-1121.md)
- [P10-1120 — Plan-correlated Join execution feedback](docs/P10-1120.md)
- [P10-1119 — Join cardinality error aggregation](docs/P10-1119.md)
- [P10-1118 — Join cardinality estimate error diagnostics](docs/P10-1118.md)
- [P10-1117 — Join statistics evidence coverage diagnostics](docs/P10-1117.md)
- [P10-1116 — Join optimizer statistics evidence diagnostics](docs/P10-1116.md)
- [P10-1106 — Table versions and mutation ChangeSets](docs/P10-1106.md)
- [P10-1105 — Incremental exact Join statistics](docs/P10-1105.md)
- [P10-1104 — Versioned Join statistics catalog](docs/P10-1104.md)
- [P10-1103 — Runtime collection of exact Join statistics](docs/P10-1103.md)
- [P10-1102 — Composite-key and exact residual Join distributions](docs/P10-1102.md)
- [P10-1101 — Multi-stage exact Join key-distribution propagation](docs/P10-1101.md)
- [P10-1100 — Exact value-frequency overlap for base-table joins](docs/P10-1100.md)
- [P10-1099 — Histogram-backed Join skew statistics](docs/P10-1099.md)
- [P10-1098 — Bound propagated Join frequency by intermediate cardinality](docs/P10-1098.md)
- [P10-1097 — Bound and validate Join-order frequency priors](docs/P10-1097.md)
- [P10-1096 — Join-order key-frequency skew propagation](docs/P10-1096.md)
- [P10-1095 — Connected-order oracle correction and hot-key skew baseline](docs/P10-1095.md)
- [P10-1094 — Exhaustive join-order work oracle](docs/P10-1094.md)
- [P10-1093 — Exhaustive multi-stage Join order oracle](docs/P10-1093.md)
- [P10-1092 — Multi-stage Join cardinality oracle](docs/P10-1092.md)
- [P10-1091 — Composite-key frequency oracle](docs/P10-1091.md)
- [P10-1090 — Duplicate-key frequency oracle for Join execution](docs/P10-1090.md)
- [P10-1089 — Exhaustive unique-key join cardinality oracle](docs/P10-1089.md)
- [P10-1088 — Exhaustive predicate-order invariance regression](docs/P10-1088.md)
- [P10-1087 — Deterministic join predicate selection](docs/P10-1087.md)
- [P10-1066 — Join key-skew estimation and telemetry](docs/P10-1066.md)
- [P10-1065 — Join hash-cardinality execution telemetry](docs/P10-1065.md)
- [P10-1064 — Expose Join hash-index cardinality](docs/P10-1064.md)
- [P10-1063 — Account local streaming group key vectors](docs/P10-1063.md)
- [P10-1062 — Reuse GroupIncremental candidate-key scratch budget](docs/P10-1062.md)
- [P10-1061 — Correct Distinct scratch-budget refunds](docs/P10-1061.md)
- [P10-1060 — Reuse eager Distinct row scratch budget](docs/P10-1060.md)
- [P10-1059 — Incremental eager Distinct index budgeting](docs/P10-1059.md)
- [P10-1058 — Pre-size canonical table key builders](docs/P10-1058.md)
- [P10-1057 — Join fallback and selectivity benchmark expansion](docs/P10-1057.md)
- [P10-1045 — Shape-bucket Distinct fallback comparisons](docs/P10-1045.md)
- [P10-1044 — Verify composite Group key framing](docs/P10-1044.md)
- [P10-1043 — Store one global Group index per encoded key](docs/P10-1043.md)
- [P10-1042 — Encode Distinct keys directly from record fields](docs/P10-1042.md)
- [P10-1041 — Reduce temporary key vectors in global Group](docs/P10-1041.md)
- [P10-1040 — Encode rational Join keys without RatString temporaries](docs/P10-1040.md)
- [P10-1039 — Reduce temporary allocations in Join key encoding](docs/P10-1039.md)
- [P10-1038 — Differential Join oracle and composite-key arity benchmarks](docs/P10-1038.md)
- [P10-1037 — Differentially verify stable multi-key Table.Sort](docs/P10-1037.md)
- [P10-1036 — Consolidate Table.Sort key storage](docs/P10-1036.md)
- [P10-1035 — Remove the redundant Sort input row snapshot](docs/P10-1035.md)
- [P10-1034 — Avoid redundant record-field copies in table constructors](docs/P10-1034.md)
- [P10-1033 — Transfer detached fields into sorted output records](docs/P10-1033.md)
- [P10-1032 — Stop Table.Sort output materialization at cancellation boundaries](docs/P10-1032.md)
- [P10-1031 — Table.Sort output materialization accounting and retry](docs/P10-1031.md)
- [P10-1030 — Table.Sort materializes unselected lazy row fields](docs/P10-1030.md)
- [P10-1029 — Table.Sort cancellation between lazy key evaluations](docs/P10-1029.md)
- [P10-1028 — GroupLazy close before initialization](docs/P10-1028.md)
- [P10-1027 — Explicit close after ExpandListColumn cancellation](docs/P10-1027.md)
- [P10-1026 — Preserve table equality buffers across cancellation](docs/P10-1026.md)
- [P10-1025 — Preserve paired table rows across equality retries](docs/P10-1025.md)
- [P10-1024 — Retain equality cleanup failures across retry](docs/P10-1024.md)
- [P10-1023 — Deduplicate nested ExpandTableColumn cleanup errors](docs/P10-1023.md)
- [P10-1022 — Multi-source iterator close replay under cancellation](docs/P10-1022.md)
- [P10-1021 — Stable iterator terminal errors take precedence over cancellation](docs/P10-1021.md)
- [P10-1020 — Replay explicit Close failures from local streaming Group](docs/P10-1020.md)
- [P10-1019 — Cross-kind ownership identity and factory-failure cleanup](docs/P10-1019.md)
- [P10-1018 — Budget accumulator ownership metadata](docs/P10-1018.md)
- [P10-1017 — Centralize incremental accumulator ownership tracking](docs/P10-1017.md)
- [P10-1016 — Cross-aggregation slice and channel ownership matrix](docs/P10-1016.md)
- [P10-1015 — Cross-aggregation accumulator ownership regression](docs/P10-1015.md)
- [P10-1014 — Slice range overflow and accumulator ownership contract](docs/P10-1014.md)
- [P10-1013 — Slice and channel GroupIncremental accumulator ownership](docs/P10-1013.md)
- [P10-1012 — Map-backed GroupIncremental accumulator ownership](docs/P10-1012.md)
- [P10-1011 — Typed-nil GroupIncremental accumulator validation](docs/P10-1011.md)
- [P10-1010 — Concurrent reservation transfer and release](docs/P10-1010.md)
- [P10-1009 — Materialization cancellation and cleanup rollback](docs/P10-1009.md)
- [P10-1008 — Materialization rollback when iterator cleanup panics](docs/P10-1008.md)
- [P10-1007 — Roll back snapshot budget when iterator cleanup fails](docs/P10-1007.md)
- [P10-1006 — Multi-hop reservation publication after partial refunds](docs/P10-1006.md)
- [P10-994 — Join → Filter → Group aggregation retry](docs/P10-994.md)
- [P10-993 — Join → Filter → Group cancellation handoff](docs/P10-993.md)
- [P10-992 — Join → GroupLocalStreaming reservation handoff](docs/P10-992.md)
- [P10-991 — Verify Join right-tail snapshot release across contexts](docs/P10-991.md)
- [P10-990 — Verify local Group lookahead reservation handoff](docs/P10-990.md)
- [P10-989 — Transfer local Group retained-row budget on retry](docs/P10-989.md)
- [P10-988 — Transfer retained Join build snapshots on retry](docs/P10-988.md)
- [P10-987 — Transfer fallback-key budget across transient comparer retry](docs/P10-987.md)
- [P10-986 — Keep transient comparer retry ahead of source cleanup](docs/P10-986.md)
- [P10-985 — Preserve comparer and source-close failures after budget handoff](docs/P10-985.md)
- [P10-984 — Distinct terminal comparer error after budget handoff](docs/P10-984.md)
- [P10-983 — Distinct fallback budget refund after context handoff and Close](docs/P10-983.md)
- [P10-982 — Fused Distinct fallback growth retry](docs/P10-982.md)
- [P10-981 — Fused comparer retry across retained-budget transfer failure](docs/P10-981.md)
- [P10-980 — Alternate fused Distinct comparer error and cancellation](docs/P10-980.md)
- [P10-979 — Commit fused Distinct comparer decisions across cancellation](docs/P10-979.md)
- [P10-978 — Filter-to-Distinct comparer retry boundary](docs/P10-978.md)
- [P10-977 — Fused Filter recovery across mixed interruption types](docs/P10-977.md)
- [P10-976 — Three-stage Filter recovery across repeated cancellation](docs/P10-976.md)
- [P10-975 — Commit rejected Filter predicates across cancellation](docs/P10-975.md)
- [P10-964 — Validate BFS queue representation on balanced wide trees](docs/P10-964.md)
- [P10-963 — Fuse metadata counting into breadth-first collection](docs/P10-963.md)
- [P10-962 — Allocate plan nodes after breadth-first collection](docs/P10-962.md)
- [P10-961 — Clone table-plan lineage directly into final storage](docs/P10-961.md)
- [P10-960 — Combine table-plan metadata staging passes](docs/P10-960.md)
- [P10-959 — Inline plan-clone target resolution](docs/P10-959.md)
- [P10-958 — Derive clone targets from breadth-first queue positions](docs/P10-958.md)
- [P10-957 — Reduce plan-clone frame metadata](docs/P10-957.md)
- [P10-956 — Store detached plan nodes in one backing array](docs/P10-956.md)
- [P10-955 — Remove per-node range bookkeeping from plan snapshots](docs/P10-955.md)
- [P10-954 — Batch output-schema snapshots across plan trees](docs/P10-954.md)
- [P10-953 — Batch lineage snapshots across detached plan trees](docs/P10-953.md)
- [P10-952 — Batch Group and Expand lineage storage](docs/P10-952.md)
- [P10-951 — Batch Table.Combine lineage source storage](docs/P10-951.md)
- [P10-950 — Batch lineage copying in schema projections](docs/P10-950.md)
- [P10-949 — Batch ColumnLineage snapshot storage](docs/P10-949.md)
- [P10-948 — Tighten Table snapshot clone ownership](docs/P10-948.md)
- [P10-947 — Reduce Table plan traversal scratch allocations](docs/P10-947.md)
- [P10-946 — Tighten plan ID allocation and clone regression coverage](docs/P10-946.md)
- [P10-945 — Reduce Table plan node ID formatting overhead](docs/P10-945.md)
- [P10-944 — Strengthen Table plan cycle regression coverage](docs/P10-944.md)
- [P10-943 — Detect cycles in live Table plan graphs](docs/P10-943.md)
- [P10-942 — Validate deep plan JSON and add traversal benchmarks](docs/P10-942.md)
- [P10-941 — Make live plan construction and rendering iterative](docs/P10-941.md)
- [P10-940 — Make plan cloning and node ID assignment iterative](docs/P10-940.md)
- [P10-939 — Reduce repeated plan construction in Table.Combine lineage](docs/P10-939.md)
- [P10-938 — Verify lazy execution edges across eager snapshot boundaries](docs/P10-938.md)
- [P10-937 — Detach eager operator plan inputs](docs/P10-937.md)
- [P10-936 — Detach materialized table plan metadata](docs/P10-936.md)
- [P10-935 — Detach delayed Buffer plan metadata from source tables](docs/P10-935.md)
- [P10-934 — Delayed Buffer multi-reader close isolation](docs/P10-934.md)
- [P10-933 — Release delayed Buffer source graph after publication](docs/P10-933.md)
- [P10-902 — mixed waiter cancellation during nested budget handoff](docs/P10-902.md)
- [P10-901 — nested generator cancellation after downstream commit](docs/P10-901.md)
- [P10-900 — three-level generator budget handoff](docs/P10-900.md)
- [P10-899 — nested generator pending-value budget handoff](docs/P10-899.md)
- [P10-898 — concurrent EvaluationContext handoff for pending List cache values](docs/P10-898.md)
- [P10-897 — validate generator lifecycle before pending publication](docs/P10-897.md)
- [P10-896 — validate pending-value generator lifecycle](docs/P10-896.md)
- [P10-895 — mixed cancellation across three nested generators](docs/P10-895.md)
- [P10-894 — canceled nested-list waiter isolation](docs/P10-894.md)
- [P10-893 — exact nested outer memoized-prefix length](docs/P10-893.md)
- [P10-892 — concurrent nested generator readers](docs/P10-892.md)
- [P10-891 — nested transform cancellation and committed-cell retry](docs/P10-891.md)
- [P10-890 — nested TransformColumns / TransformRows context handoff](docs/P10-890.md)\n- [P10-889 — TransformRows cancellation at row-budget admission](docs/P10-889.md)
- [P10-888 — TransformColumns cancellation at budget-failure boundary](docs/P10-888.md)
- [P10-887 — TransformColumns source cancellation retry](docs/P10-887.md)
- [P10-886 — TransformRows cancellation precedence and retry](docs/P10-886.md)
- [P10-885 — M-source TransformColumns relational pipeline](docs/P10-885.md)
- [P10-884 — TransformColumns multi-cell cancellation retry matrix](docs/P10-884.md)
- [P10-883 — TransformColumns cancellation precedence over callback errors](docs/P10-883.md)
- [P10-881 — Distinct budget transfer across cancellation](docs/P10-881.md)
- [P10-880 — Fused Distinct budget-transfer matrix](docs/P10-880.md)
- [P10-879 — Later-predicate terminal error lifecycle](docs/P10-879.md)
- [P10-878 — Multi-predicate fusion differential matrix](docs/P10-878.md)
- [P10-877 — Fused predicate cancellation boundaries](docs/P10-877.md)
- [P10-876 — End-to-end M table pipeline](docs/P10-876.md)
- [P10-875 — ReverseRows and RemoveRows composition](docs/P10-875.md)
- [P10-874 — RemoveRows post-read cancellation recovery](docs/P10-874.md)
- [P10-873 — Correct Table.RemoveRows offset semantics](docs/P10-873.md)
- [P10-872 — Reverse and RemoveRows composition](docs/P10-872.md)
- [P10-871 — Budgeted reverse buffering](docs/P10-871.md)
- [P10-870 — Transactional lazy plan ownership](docs/P10-870.md)
- [P10-869 — Group and column-name schema ownership](docs/P10-869.md)
- [P10-868 — Header and row lazy schema snapshot budgeting](docs/P10-868.md)
- [P10-867 — Extended lazy Table schema snapshot budgeting](docs/P10-867.md)
- [P10-866 — Additional Table schema snapshot budgeting](docs/P10-866.md)
- [P10-865 — Table.ToRows/ToColumns schema snapshot budgeting](docs/P10-865.md)
- [P10-864 — Table.Schema input snapshot budgeting](docs/P10-864.md)
- [P10-863 — Nested semantic type graph budgeting](docs/P10-863.md)
- [P10-862 — Deep schema type isolation and single-pass snapshot cloning](docs/P10-862.md)
- [P10-861 — Constructor rollback reuse and retry safety](docs/P10-861.md)
- [P10-860 — Indexed schema-name parsing and transactional staging](docs/P10-860.md)
- [P10-859 — Transactional schema argument staging](docs/P10-859.md)
- [P10-858 — Transactional materialized and FromRecords construction](docs/P10-858.md)
- [P10-857 — Transactional Table.FromRows and Table.FromColumns](docs/P10-857.md)
- [P10-856 — Transactional Table.FromList output ownership](docs/P10-856.md)
- [P10-855 — Table.FromList row-scoped splitter scratch ownership](docs/P10-855.md)
- [P10-854 — CSV quoting peak scratch accounting](docs/P10-854.md)
- [P10-853 — ToList temporary scratch and ToColumns capacity accounting](docs/P10-853.md)
- [P10-852 — Scoped budget ownership for eager table conversions](docs/P10-852.md)
- [P10-851 — Complete ToRows/ToColumns/ToList cleanup-result contract](docs/P10-851.md)
- [P10-850 — Table conversion result publication on cleanup failure](docs/P10-850.md)
- [P10-849 — Materialize close-failure reservation rollback](docs/P10-849.md)
- [P10-848 — Buffer public snapshot reservation handoff](docs/P10-848.md)
- [P10-847 — Materialize reservation detachment](docs/P10-847.md)
- [P10-846 — Delayed Buffer snapshot reservation ownership](docs/P10-846.md)
- [P10-845 — Table.View over delayed Buffer publication retry](docs/P10-845.md)
- [P10-801 — Pre-start Close and cached close failures](docs/P10-801.md)
- [P10-800 — Next after explicit Close](docs/P10-800.md)
- [P10-799 — Stable repeated EOF and Close lifecycle](docs/P10-799.md)
- [P10-798 — Close after three EvaluationContext handoffs](docs/P10-798.md)
- [P10-797 — Close refunds retained budget after Distinct comparer failure](docs/P10-797.md)
- [P10-796 — Retry a transient Distinct comparer failure in a joined pipeline](docs/P10-796.md)
- [P10-795 — Budget retry after a previously committed output row](docs/P10-795.md)
- [P10-794 — Repeated row-level predicate dependency cancellation](docs/P10-794.md)
- [P10-793 — Completed predicate dependency before budget failure](docs/P10-793.md)
- [P10-792 — Join → Project → Filter predicate dependency byte-budget recovery](docs/P10-792.md)
- [P10-791 — Join → Project → Filter predicate cancellation recovery](docs/P10-791.md)
- [P10-790 — Join → Project → Filter dependency and lazy-field semantics](docs/P10-790.md)
- [P10-789 — Multi-row Join → Filter → Project lazy-field demand](docs/P10-789.md)
- [P10-788 — Join → Filter → Project lazy-field demand](docs/P10-788.md)
- [P10-787 — RightOuter multi-match Join → Filter match-state semantics](docs/P10-787.md)
- [P10-786 — FullOuter multi-match Join → Filter tail semantics](docs/P10-786.md)
- [P10-785 — Semi Join → Filter selected-side semantics](docs/P10-785.md)
- [P10-784 — RightOuter and anti Join → Filter semantics](docs/P10-784.md)
- [P10-774 — Distinct comparer cancellation and retry state](docs/P10-774.md)\n- [P10-773 — projection/filter fusion and transform cancellation recovery](docs/P10-773.md)\n- [P10-772 — fused filter cancellation and retry invariants](docs/P10-772.md)\n- [P10-771 — validating iterator retry and terminal error invariants](docs/P10-771.md)\n- [P10-770 — Table.View evaluation and cleanup error composition](docs/P10-770.md)\n- [P10-769 — Table.View iterator Close lifecycle and cleanup errors](docs/P10-769.md)\n- [P10-768 — Table.View cancellation precedence across callback forms](docs/P10-768.md)\n- [P10-767 — Preserve cancellation across Table.View handler panics](docs/P10-767.md)\n- [P10-766 — Cancellation precedence over permanent Table.View callback errors](docs/P10-766.md)
- [P10-765 — Table.View exact callback-budget boundary and context normalization](docs/P10-765.md)
- [P10-764 — Table.View callback argument budget admission](docs/P10-764.md)
- [P10-763 — Table.View OnJoin permanent and transient error classification](docs/P10-763.md)
- [P10-762 — Table.View OnJoin cancellation guards around fallback preparation](docs/P10-762.md)
- [P10-761 — Table.View OnJoin cancellation and fresh-context retry](docs/P10-761.md)
- [P10-760 — Table.View OnJoin incompatible-schema fallback](docs/P10-760.md)
- [P10-759 — Table.View right-side OnJoin key and join-kind contract](docs/P10-759.md)
- [P10-758 — Table.View OnJoin argument contract](docs/P10-758.md)
- [P10-757 — Table.View OnJoin dispatch](docs/P10-757.md)
- [P10-756 — Table.View OnGroup dispatch](docs/P10-756.md)
- [P10-755 — Table.View column projection and distinct dispatch](docs/P10-755.md)
- [P10-754 — Table.View selection and sorting dispatch](docs/P10-754.md)
- [P10-753 — Table.View OnTake / OnSkip dispatch](docs/P10-753.md)
- [P10-752 — Table.View handler compatibility boundaries](docs/P10-752.md)
- [P10-751 — Table.View handler invocation semantics](docs/P10-751.md)
- [P10-750 — M-source Table.View pipeline coverage](docs/P10-750.md)
- [P10-749 — Table.View EOF cancellation and cleanup-error replay](docs/P10-749.md)
- [P10-748 — Composed Table.View cleanup boundaries](docs/P10-748.md)
- [P10-747 — Completion boundary across Table.View and TransformRows](docs/P10-747.md)
- [P10-746 — Table.View and TransformRows composition](docs/P10-746.md)
- [P10-745 — Terminal validation for Table.View GetRows results](docs/P10-745.md)
- [P10-744 — Contain panics at the Table.View callback boundary](docs/P10-744.md)
- [P10-743 — Table.View callback transient-error retry boundaries](docs/P10-743.md)
- [P10-742 — Table.View close and factory failure lifecycle](docs/P10-742.md)
- [P10-741 — Table.View transient and terminal error policy](docs/P10-741.md)
- [P10-740 — Typed Table.View nullable and nested optional schema round-trip](docs/P10-740.md)
- [P10-739 — Retain opened Table.View row iterators across cancellation](docs/P10-739.md)
- [P10-738 — Table.View close lifecycle before and after initialization](docs/P10-738.md)
- [P10-737 — Table.View nullable and nested optional schema fidelity](docs/P10-737.md)
- [P10-736 — Typed Table.View GetRows empty-table retry](docs/P10-736.md)
- [P10-735 — Typed Table.View GetRows completion and retry](docs/P10-735.md)
- [P10-734 — Typed callback results at Table.View cancellation boundaries](docs/P10-734.md)
- [P10-733 — Table.View closure-handler cancellation regression coverage](docs/P10-733.md)
- [P10-732 — Preserve successful Table.View callbacks across invocation cancellation checks](docs/P10-732.md)
- [P10-731 — Table.View callback cancellation regression coverage](docs/P10-731.md)
- [P10-719 — RightOuter unmatched-tail cancellation and output ownership](docs/P10-719.md)
- [P10-718 — Join build-key cancellation rollback and retry](docs/P10-718.md)
- [P10-717 — Automatic Join probe-cache cleanup](docs/P10-717.md)
- [P10-716 — Join Close releases composite probe cache](docs/P10-716.md)
- [P10-715 — Partial composite probe-key cache retry](docs/P10-715.md)
- [P10-714 — Composite probe-cache reservation retry](docs/P10-714.md)
- [P10-844 — Repeated cancellation after delayed snapshot publication](docs/P10-844.md)

# go-m

- [P10-843 — Cancellation after delayed snapshot publication](docs/P10-843.md)

- [P10-842 — Cancellation and cleanup-error retry boundary](docs/P10-842.md)

- [P10-841 — Encapsulate delayed buffer shared state](docs/P10-841.md)

- [P10-840 — Gate cancellation contention stress coverage](docs/P10-840.md)

- [P10-839 — Close during delayed materialization gate wait](docs/P10-839.md)

- [P10-838 — Canceled materializer handoff and nonblocking iterator creation](docs/P10-838.md)

- [P10-837 — Concurrent delayed Buffer publication and failure sharing](docs/P10-837.md)

- [P10-836 — Stress independent canceled delayed Buffer waiters](docs/P10-836.md)

- [P10-835 — Make delayed Buffer snapshot waits cancellable](docs/P10-835.md)

- [P10-834 — Serialize delayed Buffer iterator lifecycle](docs/P10-834.md)

- [P10-833 — Cache permanent delayed Buffer materialization failures](docs/P10-833.md)
- [P10-832 — Concurrent Delayed Buffer retry handoff](docs/P10-832.md)
- [P10-831 — Delayed Buffer transient retry lifecycle](docs/P10-831.md)

- [P10-730 — Table.View callback cancellation commit boundaries](docs/P10-730.md)

- [P10-720 — Table.View callback cancellation commit boundaries](docs/P10-720.md)

- [P10-676 — Demand-driven List.Range with retry-safe output publication](docs/P10-676.md)
- [P10-677 — List.Range argument and boundary conformance](docs/P10-677.md)
- [P10-678 — List.Range cancellation and lifecycle conformance](docs/P10-678.md)
- [P10-679 — List slicing conformance matrix](docs/P10-679.md)
- [P10-680 — Record.Combine overwrite and laziness semantics](docs/P10-680.md)
- [P10-681 — Record.FieldOrDefault and Record conformance](docs/P10-681.md)

- [P10-670 — Reserve dynamic rule capacity before list demand](docs/P10-670.md)
- [P10-669 — Replacement normalization input budgeting](docs/P10-669.md)
- [P10-668 — Incremental MatchingRows rule preparation](docs/P10-668.md)
- [P10-667 — Bounded replacement-pair inspection](docs/P10-667.md)

- [P10-666 — Matching-row criteria and fallback snapshot accounting](docs/P10-666.md)

- [P10-665 — Matching-row rule storage budget admission](docs/P10-665.md)

- [P10-664 — Preserve lazy fields for explicit matching criteria](docs/P10-664.md)

A pure-Go implementation of the Power Query M language.

**Project goal:** build an independent M language frontend and runtime in Go, using only the Go standard library. The project does not embed Node.js, Python, ANTLR, a third-party parser, or Microsoft's execution engine.

## Status

The project has progressed beyond the initial frontend stage and now contains a substantial pure-Go implementation across the lexer, AST, parser, semantic analyzer, type system, evaluator, standard library, table engine, and incremental execution infrastructure. The frontend includes source-aware lexing, expression and section parsing, structured diagnostics, dependency analysis, and generic type inference with structural constraints. The runtime includes lazy evaluation, memoizing thunks, closures, structured errors, native-function registration, typed values, and a growing set of List, Record, Table, type, and error operations. The table engine provides lazy iterator pipelines, joins, grouping, projection, sorting, structural equality, metadata propagation, schema inference, and bounded materialization. Incremental execution has expanded to dependency scheduling, revision-aware plans, checkpoints, recovery manifests and audits, concurrent task execution, persistent task-result indexes, and fenced task leases with indexed expiry scheduling. These are implementation milestones, not a claim of complete Microsoft Power Query compatibility: grammar coverage, standard-library breadth, host integration, query folding, connector behavior, and differential conformance still require systematic work. The implementation remains Go-standard-library-only; no external runtime or parser dependency is embedded.

See:
- [P10-652 — ExpandRecordColumn cancellation publication boundary](docs/P10-652.md)
- [P10-649 — Expand operator partial-reservation rollback](docs/P10-649.md)
- [P10-648 — ExpandListColumn cancellation and retry lifecycle](docs/P10-648.md)
- [P10-647 — Table working-set arithmetic overflow boundaries](docs/P10-647.md)
- [P10-650 — ExpandTableColumn context cancellation boundary](docs/P10-650.md)
- [P10-646 — ExpandTableColumn nested and outer iterator close lifecycle](docs/P10-646.md)
- [P10-645 — ExpandTableColumn transient nested-read recovery](docs/P10-645.md)
- [P10-644 — Composed Expand working-set release and retry](docs/P10-644.md)
- [P10-643 — Expand operator working-set accounting contract](docs/P10-643.md)
- [P10-642 — Complete ExpandListColumn output-vector budget accounting](docs/P10-642.md)
- [P10-641 — Complete ExpandRecordColumn output-vector budget accounting](docs/P10-641.md)
- [P10-640 — Complete ExpandTableColumn output-vector budget accounting](docs/P10-640.md)
- [P10-639 — ExpandTableColumn working-set accounting](docs/P10-639.md)
- [P10-638 — NestedJoin index capacity accounting](docs/P10-638.md)
- [P10-637 — Blocking table-operator composition budget regression](docs/P10-637.md)
- [P10-636 — Multi-destination reservation transfer interleavings](docs/P10-636.md)
- [P10-635 — Concurrent retained-reservation ownership verification](docs/P10-635.md)
- [P10-601 — Shared budgeted Value-slice growth](docs/P10-601.md)
- [P10-600 — Budget List.PositionOf result backing arrays](docs/P10-600.md)
- [P10-599 — Avoid materializing equation-criteria tuples](docs/P10-599.md)
- [P10-598 — Budget requested-key storage in List.PositionOfAny](docs/P10-598.md)
- [P10-597 — List-set slice growth boundary hardening](docs/P10-597.md)
- [P10-596 — Fingerprint validity is independent of fingerprint bytes](docs/P10-596.md)
- [P10-595 — Unified List-set insertion budget arithmetic](docs/P10-595.md)
- [P10-580 — Explicit lazy membership-index ownership transfer](docs/P10-580.md)
- [P10-586 — Release partial membership state on terminal failure](docs/P10-586.md)
- [P10-585 — Partial membership-builder initialization rollback](docs/P10-585.md)
- [P10-584 — Reject advancing a closed membership builder](docs/P10-584.md)
- [P10-583 — Closing a membership builder releases partial state](docs/P10-583.md)
- [P10-582 — Independent membership indexes survive multiple builder teardowns](docs/P10-582.md)
- [P10-581 — Transferred membership index survives builder teardown](docs/P10-581.md)
- [P10-578 — Lazy set cursor isolation across both failure phases](docs/P10-578.md)
- [P39 — Recursive type fingerprint back-reference identity](docs/P39-RECURSIVE-FINGERPRINT-BACKREFERENCES.md)
- [P40 — Subtype-cycle propagation invariants](docs/P40-SUBTYPE-CYCLE-PROPAGATION.md)
- [P41 — SCC decomposition reference verification](docs/P41-SCC-REFERENCE-VERIFICATION.md)
- [P42 — SCC-topological propagation scheduling](docs/P42-SCC-TOPOLOGICAL-SCHEDULING.md)
- [P43 — SCC adjacency construction and graph-shape benchmarks](docs/P43-SCC-ADJACENCY-PERFORMANCE.md)
- [P44 — Versioned SCC condensation cache](docs/P44-VERSIONED-SCC-CACHE.md)
- [P45 — SCC-priority propagation worklist](docs/P45-SCC-PRIORITY-WORKLIST.md)
- [P46 — SCC DAG differential validation](docs/P46-SCC-DIFFERENTIAL-VALIDATION.md)
- [P47 — SCC-local fixed-point solver](docs/P47-SCC-LOCAL-SOLVER.md)
- [P10-115 — Indexed candidate selection for shared task leases](docs/P10-115.md)
- [P10-116 — Shared lease scheduler index consistency](docs/P10-116.md)
- [P10-117 — Atomic terminal completion for shared task leases](docs/P10-117.md)
- [P10-118 — Idempotent shared lease completion and crash recovery](docs/P10-118.md)
- [P10-119 — Shared lease renewal keeps scheduler expiry indexes consistent](docs/P10-119.md)
- [P10-120 — Read-only shared task lease lookup](docs/P10-120.md)
- [P10-121 — Validate committed recovery against shared lease fencing](docs/P10-121.md)
- [P10-122 — Enforce one fencing generation per task completion](docs/P10-122.md)
- [P10-123 — Serialize committed-output publication with lease ownership](docs/P10-123.md)
- [P10-124 — Recover ambiguous transactional sink outcomes](docs/P10-124.md)
- [P10-125 — Require unambiguous transactional sink receipts](docs/P10-125.md)
- [P10-126 — Serialize concurrent recovery reconciliation](docs/P10-126.md)
- [P10-127 — Verify complete operation set before single-task recovery](docs/P10-127.md)
- [P10-128 — CAS-protected scheduler checkpoints](docs/P10-128.md)
- [P10-129 — Interrupted checkpoint history recovery](docs/P10-129.md)
- [P10-130 — Checkpoint history continuity validation](docs/P10-130.md)
- [P10-131 — Cross-instance checkpoint CAS contention](docs/P10-131.md)
- [P10-132 — Cross-process checkpoint locking](docs/P10-132.md)
- [P10-133 — Strict checkpoint lock metadata validation](docs/P10-133.md)
- [P10-158 — Atomic Host Executor registration into NativeRegistry](docs/P10-158.md)
- [P10-175 — Serialize public step evaluation with plan execution](docs/P10-175.md)
- [P10-176 — Reject pre-canceled single-step execution before mutation](docs/P10-176.md)
- [P10-177 — Context-aware session execution ownership](docs/P10-177.md)
- [P10-178 — EvaluationSession lifecycle and graceful close](docs/P10-178.md)
- [P10-179 — Session resource registry and deterministic cleanup](docs/P10-179.md)
- [P10-180 — Reference-counted resources across sessions](docs/P10-180.md)
- [P10-181 — Dependency-aware session resource teardown](docs/P10-181.md)
- [P10-182 — Cleanup state reporting and cooperative deadlines](docs/P10-182.md)
- [P10-183 — Failed cleanup recovery](docs/P10-183.md)
- [P10-184 — Resource lifecycle events and diagnostics](docs/P10-184.md)
- [P10-185 — Context-aware failed cleanup retries](docs/P10-185.md)
- [P10-186 — Context-aware shared-resource cleanup](docs/P10-186.md)
- [P10-187 — Concurrent resource manager and pool](docs/P10-187.md)
- [P10-188 — Resource manager and EvaluationSession integration](docs/P10-188.md)
- [P10-189 — Resource ownership and leak diagnostics](docs/P10-189.md)
- [P10-190 — Dependency-aware resource acquisition](docs/P10-190.md)
- [P10-191 — Resource graph snapshots and lifecycle audit](docs/P10-191.md)
- [P10-192 — Dependency-aware manager shutdown](docs/P10-192.md)
- [P10-193 — Context-preserving resource rollback](docs/P10-193.md)
- [P10-194 — ResourcePool rollback context preservation](docs/P10-194.md)
- [P10-195 — Cache-hit dependency release context](docs/P10-195.md)
- [P10-196 — Transitive dependency lifecycle verification](docs/P10-196.md)
- [P10-197 — Serialized concurrent ResourceManager shutdown](docs/P10-197.md)
- [P10-198 — Context-cancelable manager shutdown coordination](docs/P10-198.md)
- [P10-199 — Partial pool draining across aggregate dependency cycles](docs/P10-199.md)
- [P10-157 — Versioned native binding reconciliation](docs/P10-157.md)
- [P10-156 — Versioned native registry and atomic replacement](docs/P10-156.md)
- [P10-134 — Atomic lock-path claim during release](docs/P10-134.md)
- [Development plan](docs/DEVELOPMENT_PLAN.md)
- [Development status](docs/DEVELOPMENT_STATUS.md)
- [P10-497 — Lazy List.Generate state machine](docs/P10-497.md)
- [P10-498 — List.Generate callback-boundary recovery](docs/P10-498.md)
- [P10-499 — List element accessors](docs/P10-499.md)
- [P10-500 — M List removal and cardinality conformance](docs/P10-500.md)
- [P10-501 — List removal and predicate-skip conformance](docs/P10-501.md)
- [P10-502 — Retryable predicate suffix removal](docs/P10-502.md)
- [P10-503 — Prefix predicate cancellation recovery](docs/P10-503.md)
- [P10-504 — Terminal predicate failure semantics](docs/P10-504.md)
- [P10-505 — List generator terminal-state regression coverage](docs/P10-505.md)
- [P10-506 — Prefix concurrency and nested cancellation](docs/P10-506.md)
- [P10-507 — Streaming adapter source lifecycle](docs/P10-507.md)
- [P10-508 — Bounded List view iterator cleanup](docs/P10-508.md)
- [P10-509 — Lazy LastN predicate view](docs/P10-509.md)
- [P10-510 — Retryable dynamic LastN count view](docs/P10-510.md)
- [P10-511 — Retryable dynamic RemoveLastN count view](docs/P10-511.md)
- [P10-464 — WAL cleanup concurrency and restart verification](docs/P10-464.md)
- [P10-465 — Idempotent completed WAL cleanup retirement replay](docs/P10-465.md)
- [P10-466 — Fresh-process replay of Prepared WAL cleanup](docs/P10-466.md)
- [P10-467 — Confirm durable absence after WAL cleanup retirement](docs/P10-467.md)
- [P10-219 — Context-aware live task-event consumption](docs/P10-219.md)
- [Development rules and delivery requirements](docs/DEVELOPMENT_RULES.md)
- [Project progress and capability estimates](docs/PROJECT_PROGRESS.md)
- [Table runtime continuation plan (2026-12-01)](docs/TABLE_RUNTIME_CONTINUATION_2026-12-01.md)
- [Table runtime continuation plan (2026-12-02)](docs/TABLE_RUNTIME_CONTINUATION_2026-12-02.md)
- [Table runtime continuation plan (2026-12-03)](docs/TABLE_RUNTIME_CONTINUATION_2026-12-03.md)
- [P7-168 — Table.ToList allocation accounting](docs/P7-168.md)
- [P7-169 — Table.ToRows and Table.ToColumns allocation budgets](docs/P7-169.md)
- [P7-170 — Shared evaluation context in eager table constructors](docs/P7-170.md)
- [P7-171 — Table.FromColumns staging allocation budget](docs/P7-171.md)
- [P7-172 — Retained table row slot budgets](docs/P7-172.md)
- [P7-173 — Table.FromRecords schema and row allocation budgets](docs/P7-173.md)
- [P7-174 — Table materialization allocation budgets](docs/P7-174.md)
- [P7-175 — Budgeted table snapshot APIs](docs/P7-175.md)
- [P7-176 — Table constructor ownership budgets](docs/P7-176.md)
- [P7-177 — Adopt normalized eager table rows](docs/P7-177.md)
- [P7-178 — Budget normalized table schema structures before allocation](docs/P7-178.md)
- [P7-179 — Enforce materialization limits before advancing the source](docs/P7-179.md)
- [P7-180 — Preserve cleanup failures at the materialization boundary](docs/P7-180.md)
- [P7-181 — Idempotent cleanup for lazy iterator wrappers](docs/P7-181.md)
- [P7-182 — Cancellation cleanup regression](docs/P7-182.md)
- [P7-183 — Nested lazy iterator cleanup](docs/P7-183.md)
- [P7-184 — Fused pipeline close-error replay](docs/P7-184.md)
- [P7-185 — Retry-safe projection accounting](docs/P7-185.md)
- [P7-186 — Filter → Project → Distinct retry invariants](docs/P7-186.md)
- [P7-187 — Fused pipeline semantic equivalence](docs/P7-187.md)
- [P7-191 — Repair fused table iterator source integrity](docs/P7-191.md)
- [P7-192 — Fused table iterator EOF lifecycle](docs/P7-192.md)
- [P7-193 — Fused iterator source-error lifecycle](docs/P7-193.md)
- [P7-723 — Reject typed-nil lineage caches](docs/P7-723.md)
- [P7-194 — Cancellation between fused stages](docs/P7-194.md)
- [P7-195 — Project-first fused cancellation boundary](docs/P7-195.md)
- [P7-196 — Fused Distinct fallback budget retry](docs/P7-196.md)
- [P7-197 — Fused/composed lifecycle differential matrix](docs/P7-197.md)
- [P8-171 — Repeated cancellation across Filter → Project → Distinct](docs/P8-171.md)
- [P8-170 — Partial projection recovery in Project → Distinct](docs/P8-170.md)
- [P8-169 — Failed context-transfer atomicity and pipeline accounting](docs/P8-169.md)
- [P8-168 — Filter → Project → Distinct recovery pipeline](docs/P8-168.md)
- [P8-167 — Fused Project → Distinct cancellation recovery](docs/P8-167.md)
- [P8-166 — Pending fallback decision across context switch](docs/P8-166.md)
- [P8-165 — Distinct fallback index context transfer](docs/P8-165.md)
- [P8-164 — Distinct iterator live-index transfer failure](docs/P8-164.md)
- [P8-163 — Distinct reservation transfer rollback](docs/P8-163.md)
- [P8-162 — Distinct reservation context transfer](docs/P8-162.md)
- [P8-161 — Filter → Project rejected-decision cancellation boundary](docs/P8-161.md)
- [Host protocol and stdio transport](docs/HOST_PROTOCOL.md)
- [Initial M standard library and table runtime](docs/STANDARD_LIBRARY.md)
- [Section runtime](docs/SECTION_RUNTIME.md)
- [Lexer fuzzing and acceptance](docs/LEXER_FUZZING.md)
- [Parser conformance matrix](docs/PARSER_CONFORMANCE.md)
- [P8-01 — CI reliability and parser fuzzing](docs/P8-01.md)
- [P8-02 — Record type field grammar](docs/P8-02.md)
- [P8-69 — Reject lazy-list publication after owner cancellation](docs/P8-69.md)
- [P8-70 — Prevent canceled owners from publishing generator terminal states](docs/P8-70.md)
- [P8-71 — Cancellation takes precedence over ignored transient producer errors](docs/P8-71.md)
- [P8-72 — Preserve prefix indexing when a canceled successful owner is replaced](docs/P8-72.md)
- [P8-73 — Retry after transient failure when every waiter has canceled](docs/P8-73.md)
- [P8-74 — Canceled transient owner with later-index waiter takeover](docs/P8-74.md)
- [P8-75 — Mixed future-index waiters at EOF publication](docs/P8-75.md)
- [P8-76 — Mixed-index consumers at permanent-error boundary](docs/P8-76.md)
- [P8-77 — Cancellation exactly at terminal publication boundary](docs/P8-77.md)
- [P8-78 — Waiter cancellation callback lifecycle](docs/P8-78.md)
- [P8-79 — Mixed-index repeated transient producer handoff](docs/P8-79.md)
- [P8-80 — Cached-index reads during later-index production](docs/P8-80.md)
- [P8-81 — Canceled producer panic and retry](docs/P8-81.md)
- [P8-82 — Nested generator cancellation and panic recovery](docs/P8-82.md)
- [P8-83 — Nested generator error ownership and retry](docs/P8-83.md)
- [P8-84 — Mixed Thunk → Generator → Thunk evaluation](docs/P8-84.md)
- [P8-85 — Thunk evaluator depth accounting](docs/P8-85.md)
- [P8-86 — Callable execution depth accounting](docs/P8-86.md)
- [P8-87 — Legacy extension callable depth accounting](docs/P8-87.md)
- [P8-88 — Higher-order callback dispatcher depth accounting](docs/P8-88.md)
- [P8-89 — Legacy Callable depth accounting consolidation](docs/P8-89.md)
- [P8-90 — M-function callback depth accounting audit](docs/P8-90.md)
- [P8-03 — Record type field recovery](docs/P8-03.md)
- [P8-04 — Function type annotation recovery](docs/P8-04.md)
- [P8-05 — Nested type delimiter recovery](docs/P8-05.md)
- [P8-06 — Compound type dispatch and nesting](docs/P8-06.md)
- [P8-07 — Type-value depth and AST span invariants](docs/P8-07.md)
- [P8-08 — Shared depth-limit recovery boundaries](docs/P8-08.md)
- [P8-09 — Missing-expression and delimiter recovery](docs/P8-09.md)
- [P8-10 — Explicit error-expression nodes and diagnostic stability](docs/P8-10.md)
- [P8-11 — Separate parser recovery nodes from M error expressions](docs/P8-11.md)
- [P8-12 — Syntax-aware program execution boundary](docs/P8-12.md)
- [P8-13 — Consolidate syntax-safe program evaluation](docs/P8-13.md)
- [P9-01 — Function type compatibility ignores parameter names](docs/P9-01.md)
- [P9-02 — Canonical function type identity](docs/P9-02.md)
- [P9-03 — Function parameter conformance and optional nullability](docs/P9-03.md)
- [P9-04 — Callback and function optionality consistency](docs/P9-04.md)
- [P9-05 — Canonical effective domains for optional function parameters](docs/P9-05.md)
- [P9-06 — Type merge algebraic properties](docs/P9-06.md)
- [P9-07 — Associativity of type merging](docs/P9-07.md)
- [P9-08 — Canonical generic-bound fingerprints](docs/P9-08.md)
- [P9-09 — Generic constraint merge and cached-solve equivalence](docs/P9-09.md)
- [P9-10 — Structural ordering for generic constraint solving](docs/P9-10.md)
- [P9-11 — Structural identity for generic bounds](docs/P9-11.md)
- [P9-56 — Strict type descriptor record validation](docs/P9-56.md)
- [P8-14 — Section visibility and host-scope conformance](docs/P8-14.md)
- [P8-15 — Section graph preflight and failure isolation](docs/P8-15.md)
- [P8-16 — Section document conformance and CI repair](docs/P8-16.md)
- [P8-17 — M section visibility and global introspection](docs/P8-17.md)
- [P8-18 — Host globals in #shared](docs/P8-18.md)
- [P8-19 — Isolated section qualifier namespace](docs/P8-19.md)
- [P8-20 — Linked document runtime](docs/P8-20.md)
- [P8-21 — Linked document lifecycle and evaluation graph](docs/P8-21.md)
- [P8-22 — Embedded linked-document values](docs/P8-22.md)
- [P8-23 — First-class embedded-document Value](docs/P8-23.md)
- [P8-24 — Embedded record interoperability audit](docs/P8-24.md)
- [P8-25 — Embedded-document composition and lifecycle](docs/P8-25.md)
- [P8-26 — Embedded record field introspection](docs/P8-26.md)
- [P8-27 — Record introspection registration and laziness repair](docs/P8-27.md)
- [P8-28 — Lazy-preserving record transformations](docs/P8-28.md)
- [P8-29 — Value metadata and declared-type coexistence](docs/P8-29.md)
- [P8-30 — Table column conversion nullability](docs/P8-30.md)
- [P8-31 — Typed AddColumn iterator conformance](docs/P8-31.md)
- [P8-32 — Typed nullable Record expansion](docs/P8-32.md)
- [P8-33 — Projection schema preservation and allocation accounting](docs/P8-33.md)
- [P8-34 — TransformColumns type widening and projection budget regression](docs/P8-34.md)
- [P8-35 — Lazy projection retry and composed schema conformance](docs/P8-35.md)
- [P8-36 — Retry-safe lazy column operator contract](docs/P8-36.md)
- [P8-37 — TransformRows transient callback recovery](docs/P8-37.md)
- [P8-38 — TransformColumns transient cell callback recovery](docs/P8-38.md)
- [P8-39 — Per-cell TransformColumns retry progress](docs/P8-39.md)
- [P8-40 — Publish completed transform work across cancellation](docs/P8-40.md)
- [P8-41 — TransformColumns working-set budget retry](docs/P8-41.md)
- [P8-42 — Nested lazy value recovery](docs/P8-42.md)
- [P8-43 — Concurrent nested lazy demand](docs/P8-43.md)
- [P8-44 — EvaluationContext handoff and cancellation isolation](docs/P8-44.md)
- [P8-45 — Resource reservation ownership across contexts](docs/P8-45.md)
- [P8-46 — Retry across composed table operators](docs/P8-46.md)
- [P8-47 — Resource transfer across composed iterators](docs/P8-47.md)
- [P8-48 — Permanent error propagation through composed tables](docs/P8-48.md)
- [P8-49 — Nested lazy-value concurrency stress](docs/P8-49.md)
  - Metadata and declared-type preservation, malformed-handle safety, and codec boundary regressions
- [Semantic conformance matrix](docs/SEMANTIC_CONFORMANCE.md)
- [Architecture](docs/architecture.md)
- [Language specification notes](docs/language-spec.md)
- [Unicode 3.0 identifier data and regeneration](docs/UNICODE_DATA.md)

## Browser automation runtime

The optional browser subsystem is being developed independently from the M language frontend and evaluator. It includes a durable Go task lifecycle/store, a Chrome Manifest V3 adapter for ChatGPT page events, and a Native Messaging host that connects the extension to the Go task store. See [browser architecture](browser/README.md) and [Native Messaging installation](browser/native-messaging.md). This is an early integration layer; page selectors and response-completion heuristics still require browser-level validation.

## Design principles

1. Pure Go; standard library only.
2. Treat the published M language specification as the semantic authority.
3. Keep the language runtime independent from data-source connectors.
4. Model M values, types, errors, evaluation, and laziness explicitly.
5. Validate behavior with focused tests and compatibility fixtures; never equate compilation with language completeness.

## Current development

The lexer exposes a small API:

```go
l := lexer.New(`let answer = 42 in answer`)
for {
    tok := l.NextToken()
    // inspect tok
    if tok.Kind == token.EOF {
        break
    }
}
```

This is an early development snapshot, not a claim of complete M syntax or runtime compatibility.

## License

Not yet selected.


Recent standard-library additions include demand-driven `List.Generate` and `List.TransformMany`, lazy list-to-table streaming through `Table.FromRecords`, `Text.Repeat`, table transpose/schema inspection operations (`Table.Transpose`, `Table.ColumnCount`, and `Table.IsEmpty`), lazy row selection through `Table.Range` and `Table.AlternateRows`, and streaming unpivot operations through `Table.Unpivot` and `Table.UnpivotOtherColumns`, plus blocking row reversal through `Table.ReverseRows`, and schema-checked row insertion/replacement through `Table.InsertRows`, `Table.ReplaceRows`, and `Table.RemoveRows`, lazy `Table.SplitAt`, and matching-row removal/replacement through `Table.RemoveMatchingRows` and `Table.ReplaceMatchingRows`, `Table.Pivot`, `Table.Contains`, `Table.ContainsAny`, and `Table.ContainsAll`. See [standard-library semantics](docs/STANDARD_LIBRARY.md) for supported overloads, resource limits, and compatibility boundaries.

- [P7-198 — Fused Distinct operator-statistics semantics](docs/P7-198.md)

- [P7-199 — Distinct fallback retry accounting](docs/P7-199.md)

- [P7-200 — Distinct hashable-key accounting](docs/P7-200.md)
- [P7-201 — Distinct hashable-key budget retry](docs/P7-201.md)
- [P7-202 — Distinct fallback unique-value accounting](docs/P7-202.md)
- [P7-203 — Distinct fallback reservation retry](docs/P7-203.md)
- [P7-204 — Distinct fallback comparison observability](docs/P7-204.md)
- [P7-205 — Fused Project/Distinct comparison metrics](docs/P7-205.md)
- [P7-206 — Distinct fallback cancellation boundary](docs/P7-206.md)
- [P7-207 — Project/Distinct iterator lifecycle parity](docs/P7-207.md)
- [P7-208 — Project → Distinct terminal-path completion](docs/P7-208.md)
- [P7-209 — Project → Distinct projection retry cursor](docs/P7-209.md)
- [P7-210 — Project → Distinct fallback budget retry](docs/P7-210.md)
- [P7-211 — Project → Distinct hash-index budget retry](docs/P7-211.md)
- [P7-212 — Fused Filter/Project/Distinct budget retry parity](docs/P7-212.md)
- [P7-213 — Fused Filter multi-predicate retry cursor](docs/P7-213.md)
- [P7-214 — Fused Filter short-circuit and permanent-error semantics](docs/P7-214.md)
- [P7-215 — Fused predicate and cleanup error preservation](docs/P7-215.md)
- [P7-216 — Filter iterator EOF cleanup](docs/P7-216.md)
- [P7-217 — Pipeline iterator EOF and error finalization](docs/P7-217.md)
- [P7-218 — CountRows cleanup error consistency](docs/P7-218.md)
- [P7-219 — Distinct iterator EOF cleanup](docs/P7-219.md)
- [P7-220 — Lazy Group iterator finalization](docs/P7-220.md)
- [P7-221 — Streaming Group EOF and failure cleanup](docs/P7-221.md)
- [P7-222 — Group output-budget retry checkpoint](docs/P7-222.md)
- [P7-223 — Table.Sort allocation-budget ownership](docs/P7-223.md)
- [P7-224 — Sort comparer cancellation and failure semantics](docs/P7-224.md)
- [P7-225 — Distinct allocation ownership and sort-test fixture repair](docs/P7-225.md)
- [P7-226 — Incremental Group output context ownership](docs/P7-226.md)
- [P7-227 — Blocking Group output context ownership](docs/P7-227.md)
- [P7-228 — NestedJoin evaluation-context ownership](docs/P7-228.md)
- [P7-229 — Context-aware eager schema projection](docs/P7-229.md)
- [P7-230 — Lazy column projection resource budgets](docs/P7-230.md)
- [P7-231 — Streaming Join output allocation budget](docs/P7-231.md)
- [P7-232 — Retry-safe streaming Join output reservations](docs/P7-232.md)
- [P7-233 — Transactional Join index reservations](docs/P7-233.md)
- [P7-234 — Transactional NestedJoin index reservations](docs/P7-234.md)
- [P7-235 — NestedJoin base index allocation budget](docs/P7-235.md)
- [P7-236 — Transactional Table.Group working-set reservations](docs/P7-236.md)
- [P7-237 — Transactional Table.Distinct working set](docs/P7-237.md)
- [P7-238 — Transactional Table.Sort working set](docs/P7-238.md)
- [P7-239 — Table.ExpandTableColumn per-row working set](docs/P7-239.md)
- [P7-240 — Transactional Table.AggregateTableColumn working set](docs/P7-240.md)
- [P7-241 — Shared temporary Table working-set lifecycle](docs/P7-241.md)
- [P7-242 — Table operator resource-composition regression](docs/P7-242.md)
- [P7-243 — Transactional Table.Pivot working set](docs/P7-243.md)
- [P7-244 — Transactional ExpandRecordColumn row working set](docs/P7-244.md)
- [P7-245 — Transactional ExpandListColumn row working set](docs/P7-245.md)
- [P7-246 — Transactional Table.Unpivot iterator working set](docs/P7-246.md)
- [P7-247 — Transactional Table.Combine row working set](docs/P7-247.md)
- [P7-248 — Expand → Unpivot → Combine resource composition](docs/P7-248.md)
- [P7-249 — Shared projection and transformation row working set](docs/P7-249.md)
- [P7-250 — Overflow-safe dynamic Table working-set estimates](docs/P7-250.md)
- [P7-251 — Cancellation and retry cleanup for transformation iterators](docs/P7-251.md)
- [P7-252 — Deep transformation pipeline working-set pressure test](docs/P7-252.md)
- [P7-253 — Table working-set accounting audit](docs/P7-253.md)
- [P7-254 — Saturating Table execution statistics](docs/P7-254.md)
- [P7-255 — Saturating iterator lifecycle counters](docs/P7-255.md)

- [P7-265 — Thunk waiter takeover after owner cancellation](docs/P7-265.md)

- [P7-266 — Deterministic thunk waiter synchronization](docs/P7-266.md)

- [P7-267 — Multi-waiter Thunk takeover](docs/P7-267.md)

- [P7-268 — Concurrent Thunk panic propagation](docs/P7-268.md)

- [P7-269 — Multi-waiter cancellation isolation](docs/P7-269.md)

- [P7-270 — Thunk state-transition matrix](docs/P7-270.md)

- [P7-271 — Concurrent Lazy Record field access](docs/P7-271.md)

- [P7-272 — Concurrent Lazy List item access](docs/P7-272.md)

- [P7-273 — Cross-Section dependency graph regressions](docs/P7-273.md)

- [P7-274 — Cross-Section failure propagation and retry](docs/P7-274.md)

- [P7-275 — Nested Record/List dependencies across Sections](docs/P7-275.md)

- [P7-276 / P7-277 — Nested-container concurrency and mixed cycles](docs/P7-276-277.md)

- P7-278 cancellation isolation is covered in [the P7-276/277/278 development note](docs/P7-276-277.md).

- [P7-279 — ListIterator consumer-context and cancellation regressions](docs/P7-279.md)

- [P7-281 / P7-282 — Nested streaming pipeline budget and retry](docs/P7-281-282.md)

- [P7-283 — Wrapped dynamic-list exhaustion](docs/P7-283.md)

- [P7-284 — Sticky dynamic-list iterator exhaustion](docs/P7-284.md)

- [P7-285 — Release terminal dynamic-list producer closures](docs/P7-285.md)

- [P7-286 — Dynamic List.Transform retry and demand regressions](docs/P7-286.md)

- [P7-287 — Release exhausted List.TransformMany item state](docs/P7-287.md)

- [P7-288 — Dynamic List to Table.FromList interoperability](docs/P7-288.md)

- [P7-289 — Table.FromList cancellation and budget boundaries](docs/P7-289.md)

- [P7-290 — Dynamic List interoperability for row/column table constructors](docs/P7-290.md)

- [P7-291 — Cancellation for empty table constructors](docs/P7-291.md)

- [P7-292 — Optional cells in ragged table conversions](docs/P7-292.md)

- [P7-293 — Optional cells across lazy table pipelines](docs/P7-293.md)

- [P7-294 — Demand-driven lazy projection and field access](docs/P7-294.md)

- [P7-295 — Fused predicate stage ordering](docs/P7-295.md)

- [P7-296 — Linear-time chained projection resolution](docs/P7-296.md)

- [P7-297 — Linear-time wide projection lookup](docs/P7-297.md)

- [P7-298 — Push projection through column rename](docs/P7-298.md)

- [P7-299 — Collapse chained lazy rename mappings](docs/P7-299.md)

- [P7-300 — Compose projection and rename field lineage](docs/P7-300.md)

- [P7-301 — Centralize lazy table field lineage](docs/P7-301.md)

- [P7-302 — Structured column lineage in table plans](docs/P7-302.md)

- [P7-303 — Explicit column-lineage tracing API](docs/P7-303.md)

- [P7-304 — Lineage coverage for schema operators](docs/P7-304.md)

- [P7-305 — Explicit multi-input column lineage](docs/P7-305.md)

- [P7-306 — Nested expansion and grouping-key lineage](docs/P7-306.md)

- [P7-307 — Explicit aggregation dependency metadata](docs/P7-307.md)

- [P7-308 — Recursive column dependency graphs](docs/P7-308.md)

- [P7-309 — Lineage graph queries and interchange](docs/P7-309.md)
- [P7-310 — Bounded lineage tracing and multi-source impact](docs/P7-310.md)

- [P7-311 — Shared table lineage graph and dependency matrix](docs/P7-311.md)

- [P7-312 — Single-pass table lineage and impact paths](docs/P7-312.md)


- [P7-322 — Dynamic List.Transform pipeline fusion](docs/P7-322.md)
- [P7-323 — Preserve dynamic List.Transform fusion boundaries](docs/P7-323.md)

- [P7-324 — Dynamic List.Transform semantic equivalence](docs/P7-324.md)

- [P7-325 — Lazy List.TransformMany](docs/P7-325.md)

- [P7-326 — TransformMany downstream transform pipeline](docs/P7-326.md)

- [P7-327 — Select, Transform, and TransformMany streaming composition](docs/P7-327.md)

- [P7-328 — Standard Library Registration Integrity](docs/P7-328.md)

- [P7-329 — TransformMany Error Index Accuracy](docs/P7-329.md)

- [P7-330 — TransformMany Retry and Concurrent Consumption](docs/P7-330.md)

- [P7-331 — TransformMany Cancellation Recovery and Empty Collections](docs/P7-331.md)

- [P7-332 — Independent List Iterator Semantics](docs/P7-332.md)

- [P7-333 — Cancellation Retry Boundaries Across Lazy List Pipelines](docs/P7-333.md)

- [P7-345 — Table.Buffer preserves nested lazy record fields](docs/P7-345.md)
- [P7-346 — Table.Buffer defers nested record field errors](docs/P7-346.md)
- [P7-347 — Preserve Distinct plan lineage in table snapshots](docs/P7-347.md)
- [P7-348 — Keep diagnostic formatting lazy](docs/P7-348.md)
- [P7-349 — Preserve lazy boundaries in error diagnostics](docs/P7-349.md)
- [P7-350 — Make Go formatting safe for runtime values](docs/P7-350.md)
- [P7-351 — Expand diagnostic formatting coverage](docs/P7-351.md)
- [P7-352 — Do not cache successful results after owner cancellation](docs/P7-352.md)
- [P7-353 — Enforce caller cancellation at Thunk publication and cache-read boundaries](docs/P7-353.md)


- [P7-367 — Bounded structural equality traversal work](docs/P7-367.md)


- [P7-368 — Structural equality work-stack memory budget](docs/P7-368.md)


- [P7-369 — Incremental structural equality cursors](docs/P7-369.md)


- [P7-370 — Streaming dynamic List equality](docs/P7-370.md)


- [P7-371 — Equality frame lifecycle and reference release](docs/P7-371.md)

- [P7-372 — Mixed known/dynamic List equality](docs/P7-372.md)

- [P7-373 — Distinct comparison-state cleanup](docs/P7-373.md)

- [P7-374 — Distinct fallback retained-slot accounting](docs/P7-374.md)

- [P7-375 — Shared hash-index budget constants](docs/P7-375.md)

- [P7-376 — Explicit index-slice capacity budgets](docs/P7-376.md)
- [P7-377 — Incremental Group state-slice capacity budgets](docs/P7-377.md)
- [P7-378 — Atomic incremental Group and hash-index reservations](docs/P7-378.md)
- [P7-379 — Composite Group fallback-index capacity accounting](docs/P7-379.md)
- [P7-380 — Atomic Join index-entry reservations](docs/P7-380.md)
- [P7-381 — Explicit Join match-tracking bitmap budget](docs/P7-381.md)
- [P7-382 — Join index reservation ownership and Close lifecycle](docs/P7-382.md)
- [P7-383 — Provisional Join output reservation lifecycle](docs/P7-383.md)
- [P7-384 — Nested expansion iterator close-error replay](docs/P7-384.md)
- [P7-385 — Join cleanup under probe Close failure](docs/P7-385.md)
- [P7-386 — Owned reservations for Join build snapshots](docs/P7-386.md)
- [P7-387 — Join build reservation terminal-path coverage](docs/P7-387.md)
- [P7-388 — Join reservation ownership across context retries](docs/P7-388.md)
- [P7-389 — Repeated Join retries across reservation owners](docs/P7-389.md)
- [P7-390 — NestedJoin temporary index lifetime](docs/P7-390.md)
- [P7-391 — NestedJoin input snapshot ownership](docs/P7-391.md)
- [P7-392 — Blocking table operator snapshot ownership](docs/P7-392.md)
- [P7-393 — Pivot temporary snapshot ownership](docs/P7-393.md)
- [P7-394 — GroupIncremental temporary working-set ownership](docs/P7-394.md)
- [P7-395 — Incremental accumulator lifecycle contract](docs/P7-395.md)
- [P7-396 — Incremental accumulator preflight budget admission](docs/P7-396.md)

- [P7-397 — Per-group accumulator preflight admission](docs/P7-397.md)

- [P7-398 — Incremental grouping cleanup result handling](docs/P7-398.md)

- [P7-399 — Join cleanup on probe-source close failure](docs/P7-399.md)

- [P7-400 — Distinct retained-index budget lifecycle](docs/P7-400.md)

- [P7-401 — Reservation ownership synchronization](docs/P7-401.md)

- [P7-402 — Streaming Join index reservation ownership](docs/P7-402.md)

- [P7-403 — Temporary table working-set reservation ownership](docs/P7-403.md)

- [P7-404 — Incremental Group reservation arithmetic](docs/P7-404.md)

- [P7-405 — Sort temporary output reservation](docs/P7-405.md)

- [P7-406 — GroupIncremental accumulator shrink refunds](docs/P7-406.md)


- [P7-407 — Reconcile accumulator memory after Result](docs/P7-407.md)

- [P7-408 — Result-phase accumulator growth admission](docs/P7-408.md)

- [P7-409 — Preserve accumulator Result and budget errors](docs/P7-409.md)

- [P7-410 — Preserve accumulator Result and Close errors](docs/P7-410.md)

- [P7-411 — Preserve cancellation and source iterator cleanup errors](docs/P7-411.md)

- [P7-412 — Reject grouped results after source cleanup failure](docs/P7-412.md)

- [P7-413 — Detach upstream iterators on Close](docs/P7-413.md)

- [P7-414 — Preserve early Close errors on subsequent Next](docs/P7-414.md)

- [P7-415 — Nested iterator lifecycle regression matrix](docs/P7-415.md)

- [P7-416 — Distinct retained-budget context rebinding](docs/P7-416.md)

- [P7-417 — Join and Distinct composed reservation ownership](docs/P7-417.md)

- [P7-418 — Join → Distinct → GroupIncremental cancellation lifecycle](docs/P7-418.md)

- [P7-419 — Table callbacks stop at source-cancellation boundary](docs/P7-419.md)

- [P7-420 — Retry-safe streaming Join output publication](docs/P7-420.md)

- [P7-421 — Retry-safe streaming Join probe-key preparation](docs/P7-421.md)

- [P7-422 — Retry-safe Join build-index key evaluation](docs/P7-422.md)

- [P7-423 — Retry-safe local streaming Group checkpoints](docs/P7-423.md)

- [P7-424 — Exactly-once Group aggregation callback publication](docs/P7-424.md)

- [P7-425 — Join → Local Group cancellation recovery](docs/P7-425.md)

- [P7-426 — Local Group source-EOF cancellation checkpoint](docs/P7-426.md)

- [P7-427 — Streaming Join probe-EOF cancellation checkpoint](docs/P7-427.md)

- [P7-428 — Join → Local Group → Filter → Project cancellation recovery](docs/P7-428.md)

- [P7-429 — GroupIncremental cancellation boundaries](docs/P7-429.md)

- [P7-430 — GroupIncremental cleanup and accounting callback cancellation](docs/P7-430.md)

- [P7-431 — GroupIncremental retained-byte callback phase coverage](docs/P7-431.md)

- [P7-432 — Join/Group pipeline preserves source and cleanup failures](docs/P7-432.md)

- [P7-433 — Concurrent reservation ownership isolation](docs/P7-433.md)

- [P7-434 — Zero-byte reservation lifecycle consistency](docs/P7-434.md)

- [P7-435 — Zero-cost working-set request lifecycle](docs/P7-435.md)

- [P7-436 — Concurrent operations on a shared working-set owner](docs/P7-436.md)

- [P7-437 — Saturating table slice-growth budget arithmetic](docs/P7-437.md)

- [P7-438 — Checked Join memory estimate aggregation](docs/P7-438.md)

- [P7-439 — Guard Group retained-row and key-entry estimates](docs/P7-439.md)

- [P7-440 — Linearizable retained-reservation release races](docs/P7-440.md)

- [P7-441 — Table working-set lifecycle race coverage](docs/P7-441.md)

- [P7-442 — Join, Expand, and Distinct composition regression](docs/P7-442.md)

- [P7-443 — Join to Group shared evaluation budget](docs/P7-443.md)

- [P7-444 — Distinct to Group lazy pipeline composition](docs/P7-444.md)

- [P7-445 — Join, Distinct, Group and Filter pipeline](docs/P7-445.md)

- [P7-446 — Projected multi-operator pipeline and budget retry](docs/P7-446.md)

- [P7-447 — Fused predicate visibility and short-circuit semantics](docs/P7-447.md)

- [P7-448 — Fused predicate-stage retry matrix](docs/P7-448.md)

- [P7-449 — Fused Distinct boundary differential matrix](docs/P7-449.md)

- [P7-450 — Fused Distinct ordering and rejected-duplicate differential matrix](docs/P7-450.md)

- [P7-451 — Distinct null and composite-key equality](docs/P7-451.md)

- [P7-452 — Nested Record/List keys through Table.Distinct](docs/P7-452.md)
- [P7-453 — Table.Distinct equation criteria](docs/P7-453.md)
- [P7-454 — Table.Distinct comparer functions](docs/P7-454.md)
- [P7-455 — Table.Group comparer support](docs/P7-455.md)
- [P7-456 — NestedJoin key equality comparers](docs/P7-456.md)
- [P7-457 — ExpandTableColumn optional source fields](docs/P7-457.md)
- [P7-458 — NestedJoin comparer × JoinKind matrix](docs/P7-458.md)
- [P7-459 — Standard-library enum module conformance](docs/P7-459.md)

- [P7-460 — GroupKind consumer semantics](docs/P7-460.md)

- [P7-461 — MissingField semantics for column removal and renaming](docs/P7-461.md)

- [P7-462 — Deterministic column-operation diagnostics](docs/P7-462.md)

- [P7-463 — TransformColumnTypes query-plan lineage](docs/P7-463.md)

- [P7-464 — TransformColumns column lineage](docs/P7-464.md)

- [P7-465 — AddIndexColumn pass-through lineage](docs/P7-465.md)

- [P7-466 — AddIndexColumn lineage through the M API](docs/P7-466.md)

- [P7-467 — Table.AddColumn pass-through lineage](docs/P7-467.md)

- [P7-468 — Static AddColumn expression dependencies](docs/P7-468.md)

- [P7-469 — Let-bound AddColumn dependencies](docs/P7-469.md)

- [P7-470 — AddColumn lexical shadowing and row aliases](docs/P7-470.md)

- [P7-471 — Parenthesized row aliases in AddColumn lineage](docs/P7-471.md)

- [P7-472 — Nested Record/List dependency traversal](docs/P7-472.md)

- [P7-473 — Captured row dependencies in nested functions](docs/P7-473.md)

- [P7-474 — Shared lexical scopes for nested functions and catch handlers](docs/P7-474.md)

- [P7-475 — Structured column dependency analysis](docs/P7-475.md)

- [P7-476 — Source-aware dependency diagnostics](docs/P7-476.md)

- [P7-477 — Column reference provenance](docs/P7-477.md)

- [P7-478 — Expression provenance in table lineage](docs/P7-478.md)

- [P7-479 — Lineage propagation through rename and duplication](docs/P7-479.md)


- [P7-492 — Lineage graph property and fuzz invariants](docs/P7-492.md)

- [P7-493 — Output-level lineage impact summaries](docs/P7-493.md)

- [P7-494 — Path-aware dependency matrix](docs/P7-494.md)

- [P7-495 — Batched exact-source impact queries](docs/P7-495.md)

- [P7-496 — Reusable indexed impact-path queries](docs/P7-496.md)

- [P7-497 — Iterative deep-graph impact traversal](docs/P7-497.md)

- [P7-498 — Position-indexed BFS and reusable batch traversal buffers](docs/P7-498.md)

- [P7-499 — Shared-root lineage impact propagation](docs/P7-499.md)

- [P7-500 — Reverse output-to-source lineage queries](docs/P7-500.md)

- [P7-501 — Randomized lineage query conformance and sparse-terminal indexing](docs/P7-501.md)



- [P7-502 — Path-consistent reverse lineage traversal](docs/P7-502.md)
- [P7-503 — Bounded reverse lineage source expansion](docs/P7-503.md)

- [P7-504 — Interned path-prefix storage for reverse lineage](docs/P7-504.md)

- [P7-505 — Reusable reverse-lineage query workspace](docs/P7-505.md)

- [P7-506 — Cancellable reverse-lineage queries](docs/P7-506.md)

- [P7-507 — Shared lineage graph BFS engine](docs/P7-507.md)

- [P7-508 — Context-aware and budgeted indexed traversal](docs/P7-508.md)

- [P7-509 — Batch lineage fallback migration](docs/P7-509.md)

- [P7-510 — Payload-aware shared lineage traversal](docs/P7-510.md)
- [P7-511 — Path-heavy reverse lineage benchmarks](docs/P7-511.md)
- [P7-512 — BFS enqueue hot-path optimization](docs/P7-512.md)
- [P7-513 — Clear retained payloads in reusable lineage BFS workspaces](docs/P7-513.md)

- [P7-514 — Release queued lineage payloads on every traversal exit](docs/P7-514.md)

- [P7-515 — Unify indexed lineage traversal on the shared BFS kernel](docs/P7-515.md)

- [P7-516 — Randomized differential coverage for indexed lineage queries](docs/P7-516.md)

- [P7-517 — Randomized traversal-budget and cancellation conformance](docs/P7-517.md)

- [P7-518 — Indexed lineage BFS shape benchmarks](docs/P7-518.md)

- [P7-519 — Dense visited-state storage for indexed lineage BFS](docs/P7-519.md)

- [P7-520 — Adaptive visited storage for local and broad lineage traversals](docs/P7-520.md)

- [P7-521 — Pooled lineage workspaces and generation-stamped visited state](docs/P7-521.md)

- [P7-522 — Batched lineage traversal](docs/P7-522.md)

- [P7-523 — Simultaneous multi-source lineage BFS](docs/P7-523.md)

- [P7-524 — Multi-source lineage path witnesses](docs/P7-524.md)

- [P7-525 — Bounded batch reconstruction and differential validation](docs/P7-525.md)

- [P7-526 — Concurrent batch path readers and comparative benchmarks](docs/P7-526.md)

- [P7-527 — Interpreted function parameter and return type enforcement](docs/P7-527.md)

- [P7-528 — Runtime function signature conformance](docs/P7-528.md)

- [P7-529 — Declarative native function type metadata](docs/P7-529.md)

- [P7-530 — Named function parameter compatibility and higher-order calls](docs/P7-530.md)

- [P7-531 — Declarative signatures for core standard-library functions](docs/P7-531.md)

- [P7-532 — Expanded standard-library signature coverage](docs/P7-532.md)

- [P7-533 — Table, Error, and numeric intrinsic signatures](docs/P7-533.md)
- [P7-534 — Text, Record, and conversion intrinsic signatures](docs/P7-534.md)
- [P7-535 — Optional-parameter contract tests](docs/P7-535.md)
- [P7-536 — Standard-library optional metadata audit](docs/P7-536.md)
- [P7-537 — Callable signature validation](docs/P7-537.md)
- [P7-538 — Optional argument omission provenance](docs/P7-538.md)
- [P7-540 — Lazy native demand evaluation and memoization](docs/P7-540.md)
- [P7-541 — Lazy native argument error memoization](docs/P7-541.md)
- [P7-542 — Native return-type parity across invocation modes](docs/P7-542.md)
- [P7-543 — Closure and Native named-argument binding parity](docs/P7-543.md)

- [P7-554 — Fail-closed AST cloning](docs/P7-554.md)

- [P7-555 — Complete program and section AST snapshots](docs/P7-555.md)

- [P7-556 — Runtime-owned AST snapshots for deferred evaluation](docs/P7-556.md)

- [P7-557 — Typed-nil-safe AST cloning and parser-shape fuzzing](docs/P7-557.md)

- [P7-558 — Runtime typed-nil expression boundary](docs/P7-558.md)

- [P7-559 — AST clone coverage matrix and slice-shape preservation](docs/P7-559.md)

- [P7-560 — Reusable expression snapshot plans](docs/P7-560.md)

- [P7-561 — First compiled expression nodes](docs/P7-561.md)

- [P7-562 — Compiled lazy let scopes](docs/P7-562.md)

- [P7-563 — Compiled function bodies and closures](docs/P7-563.md)


- [P7-564 — Compiled Each, Error, and Try expressions](docs/P7-564.md)


- [P7-565 — Compiled invocation with shared callable binding](docs/P7-565.md)


- [P7-566 — Compiled field and item access](docs/P7-566.md)


- [P7-567 — Compiled projections, sections, and type values](docs/P7-567.md)


- [P7-568 — Compiled lazy list and record constructors](docs/P7-568.md)


- [P7-569 — M metadata expressions](docs/P7-569.md)


- [P7-570 — Standard-library metadata access and replacement](docs/P7-570.md)


- [P7-571 — Metadata and declared-type coexistence](docs/P7-571.md)


- [P7-572 — Metadata propagation baseline](docs/P7-572.md)


- [P7-573 — Metadata removal and construction-boundary semantics](docs/P7-573.md)

- [P7-574 — Table metadata construction boundaries](docs/P7-574.md)

- [P7-575 — Nested metadata scope and annotation isolation](docs/P7-575.md)

- [P7-576 — Metadata scope across list indexing](docs/P7-576.md)

- [P7-577 — Metadata through list transforms](docs/P7-577.md)

- [P7-578 — Metadata scope across table extraction](docs/P7-578.md)

- [P7-579 — Metadata through table buffering and cell transformations](docs/P7-579.md)

- [P7-580 — Metadata across table combination and grouping](docs/P7-580.md)

- [P7-581 — Metadata through flat and nested table joins](docs/P7-581.md)

- [P7-582 — Join kinds, unmatched rows, and container metadata](docs/P7-582.md)
- [P7-583 — Metadata on unmatched and duplicate Join rows](docs/P7-583.md)
- [P7-584 — NestedJoin metadata across duplicate rows and repeated traversal](docs/P7-584.md)
- [P7-585 — Cell metadata through table and record expansion](docs/P7-585.md)
- [P7-586 — Metadata semantics for column transformations and generated values](docs/P7-586.md)
- [P7-587 — Table.Combine cell metadata isolation](docs/P7-587.md)

- [P7-588 — AddColumn metadata across lazy traversals](docs/P7-588.md)
- [P7-589 — Table.TransformRows lazy runtime support](docs/P7-589.md)

- [P7-590 — TransformRows lifecycle and TransformColumns metadata coverage](docs/P7-590.md)

- [P7-591 — Table.TransformRows terminal failure cleanup](docs/P7-591.md)

- [P7-592 — Unified table column lineage construction](docs/P7-592.md)

- [P7-593 — Whole-row dependencies in generated-column lineage](docs/P7-593.md)

- [P7-594 — Cross-operator nested-field lineage](docs/P7-594.md)

- [P7-638 — Table lineage root validation](docs/P7-638.md)

- [P7-639 — Table lineage node-state and edge consistency](docs/P7-639.md)

- [P7-640 — Structural diff impact classification](docs/P7-640.md)

- [P7-641 — Minimal lineage subgraph extraction](docs/P7-641.md)

- [P7-642 — Before/after impact subgraph assembly](docs/P7-642.md)

- [P7-643 — Indexed snapshot reconciliation](docs/P7-643.md)

- [P7-644 — Stable-slot compaction](docs/P7-644.md)

- [P7-645 — Incremental dependency-matrix refresh for root changes](docs/P7-645.md)

- [P7-646 — Shared-node reverse output-reference index](docs/P7-646.md)

- [P7-647 — Batched dependency-row traversal workspace](docs/P7-647.md)

- [P7-668 — Per-output revision spans and lifecycle classification](docs/P7-668.md)


- [P7-690 — Per-operation physical mapping coverage](docs/P7-690.md)


- [P7-691 — Bidirectional physical/logical mapping index](docs/P7-691.md)


- [P7-692 — Versioned physical-plan snapshots](docs/P7-692.md)

- [P7-693 — Physical execution plan structural diff](docs/P7-693.md)

- [P7-694 — Cross-version logical/physical correlation](docs/P7-694.md)

- [P7-695 — Physical-plan change impact analysis](docs/P7-695.md)

- [P7-696 — Column-level incremental recompute decisions](docs/P7-696.md)

- [P7-697 — Shared incremental execution DAG and staged scheduling](docs/P7-697.md)

- [P7-698 — Incremental execution run lifecycle](docs/P7-698.md)

- [P7-699 — Execution checkpoints and recovery](docs/P7-699.md)
- [P7-700 — Validate persisted execution snapshot invariants](docs/P7-700.md)
- [P7-701 — Atomic file-backed execution checkpoints](docs/P7-701.md)
- [P7-702 — End-to-end file checkpoint recovery and state invariants](docs/P7-702.md)
- [P7-703 — Revisioned checkpoint compare-and-swap](docs/P7-703.md)
- [P7-704 — Cross-instance checkpoint locking](docs/P7-704.md)
- [P7-705 — Checkpoint history and revision restore](docs/P7-705.md)
- [P7-706 — Checkpoint integrity audit and retention](docs/P7-706.md)
- [P7-707 — Crash artifact inspection and cleanup](docs/P7-707.md)
- [P8-01 — CI reliability and parser fuzzing](docs/P8-01.md)
- [P8-02 — Record type field grammar](docs/P8-02.md)

- [P8-98 — Single-buffer ownership for eager List range operations](docs/P8-98.md)

- [P8-99 — Single-buffer ownership for List.Split](docs/P8-99.md)

- [P8-100 — Single-buffer ownership for List.Repeat](docs/P8-100.md)

- [P8-101 — Account retained index memory in List.IsDistinct](docs/P8-101.md)

- [P8-102 — Transfer owned list buffers in structural snapshots](docs/P8-102.md)

- [P8-103 — Transfer owned record snapshot buffers](docs/P8-103.md)

- [P8-104 — Budget Record.FromTable materialization](docs/P8-104.md)

- [P8-105 — Exact-capacity Table snapshots](docs/P8-105.md)

- [P8-106 — Budget Record thunk snapshots and wrappers](docs/P8-106.md)

- [P8-107 — Budget Record reorder and transform workspaces](docs/P8-107.md)

- [P8-108 — Budget Record.HasFields and Record.FromList](docs/P8-108.md)

- [P8-109 — Budget Record.ToTable row materialization](docs/P8-109.md)

- [P8-132 — Lazy Group permanent initialization failure cleanup](docs/P8-132.md)
- [P8-133 — Join permanent build initialization failure lifecycle](docs/P8-133.md)
- [P8-134 — Join hash-index key failure lifecycle](docs/P8-134.md)
- [P8-135 — Join close after transient index admission failure](docs/P8-135.md)
- [P8-136 — Early close across nested Join/Distinct/Group](docs/P8-136.md)
- [P8-137 — Partial iterator factory rollback](docs/P8-137.md)
- [P8-138 — Preserve explicit Close failures in Table.Combine](docs/P8-138.md)
- [P8-139 — Preserve explicit Close failures in streaming Join](docs/P8-139.md)
- [P8-140 — Verify Table.Combine terminal and cleanup error aggregation](docs/P8-140.md)
- [P8-141 — Preserve ExpandTableColumn cleanup failures after Close](docs/P8-141.md)

- [P8-142 — Preserve ExpandListColumn iterator cleanup failures](docs/P8-142.md)

- [P8-143 — ExpandTableColumn terminal lifecycle](docs/P8-143.md)

- [P8-144 — Combine and TransformColumns iterator terminal lifecycle](docs/P8-144.md)

- [P8-145 — TransformRows terminal-state and replay contract](docs/P8-145.md)

- [P8-146 — Shared transform iterator terminal cleanup](docs/P8-146.md)

- [P8-147 — Multi-source iterator lifecycle matrix](docs/P8-147.md)

- [P8-148 — Join terminal replay and Group close semantics](docs/P8-148.md)

- [P8-149 — GroupIncremental cleanup error matrix](docs/P8-149.md)

- [P8-150 — Incremental accumulator ownership and factory panic safety](docs/P8-150.md)

- [P8-151 — Cleanup panic isolation and working-set release](docs/P8-151.md)

- [P7-712 — Multi-output schedule consistency and determinism](docs/P7-712.md)

- [P7-713 — Generated multi-output DAG schedule conformance](docs/P7-713.md)

- [P7-714 — Single-pass multi-output schedule materialization](docs/P7-714.md)

- [P7-715 — Added and removed output path lifecycle](docs/P7-715.md)

- [P7-716 — Incremental route retention and affected-output normalization](docs/P7-716.md)

- [P7-717 — Explicit invalidation overrides cache reuse](docs/P7-717.md)

- [P7-718 — Revision impact to execution-plan adapter](docs/P7-718.md)

- [P7-719 — Revision cache cleanup by semantic reachability](docs/P7-719.md)

- [P7-720 — Publish-before-cleanup revision lifecycle](docs/P7-720.md)

- [P7-721 — Batch publication failure and cancellation safety](docs/P7-721.md)
- [P7-729 — Cancellation-safe revision commit boundaries](docs/P7-729.md)
- [P7-730 — Revision coordinator contention and recovery stress](docs/P7-730.md)
- [P7-731 — Generation-fenced revision cache publication](docs/P7-731.md)
- [P7-732 — Generation-fenced obsolete-cache cleanup](docs/P7-732.md)

- [P7-733 — Lineage revision generation exhaustion](docs/P7-733.md)
- [P7-734 — Generation-fenced obsolete cache cleanup regression](docs/P7-734.md)

- [P7-735 — Revision begin/cleanup linearizability regression](docs/P7-735.md)

- [P7-736 — Cancellation-aware lineage revision coordinator](docs/P7-736.md)

- [P7-737 — Explicit revision completion and active-slot release](docs/P7-737.md)

- [P7-738 — Cancellation and coordinator slot release](docs/P7-738.md)

- [P7-739 — Atomic revision commit barrier](docs/P7-739.md)

- [P7-740 — Revision-bound checkpoints](docs/P7-740.md)

- [P7-741 — Checkpoint recovery](docs/P7-741.md)

- [P7-742 — Revision concurrency stress tests](docs/P7-742.md)

- [P7-743 — Incremental execution / Revision integration](docs/P7-743.md)

- [P7-754 — Run-wide committed task recovery](docs/P7-754.md)

- [P7-755 — Cursor pagination for task result journals](docs/P7-755.md)

- [P7-756 — Bounded, cancellable task-result scans](docs/P7-756.md)

- [P7-757 — Resumable task-result scans](docs/P7-757.md)

- [P7-758 — Concurrent DAG recovery](docs/P7-758.md)

- [P7-759 — Durable progress checkpoints for concurrent recovery](docs/P7-759.md)

- [P7-760 — Fault injection for concurrent recovery](docs/P7-760.md)

- [P7-761 — Persistent per-run task-result index](docs/P7-761.md)

- [P7-762 — Task-result index consistency audit](docs/P7-762.md)

- [P7-763 — Operation-level recovery manifests](docs/P7-763.md)

- [P7-764 — Durable task completion manifest store](docs/P7-764.md)

- [P7-765 — Producer-side multi-operation commit protocol](docs/P7-765.md)

- [P7-766 — Strict committed-run recovery consistency audit](docs/P7-766.md)
- [P7-767 — Run-scoped producer/audit barrier](docs/P7-767.md)
- [P7-768 — Cross-process file-backed run barrier](docs/P7-768.md)
- [P7-769 — Lock ownership metadata and versioned audit snapshots](docs/P7-769.md)
- [P7-770 — Durable immutable audit snapshot history](docs/P7-770.md)
- [P7-771 — Journal identity and historical audit comparison](docs/P7-771.md)
- [P7-772 — Read-only cross-store recovery preflight](docs/P7-772.md)
- [P7-773 — Deterministic recovery plan and durable publication](docs/P7-773.md)

- [P7-825 — Nullability-preserving conditional type joins](docs/P7-825.md)
- [P7-826 — Structural conditional branch joins](docs/P7-826.md)
- [P7-827 — Nullable structural branch joins](docs/P7-827.md)
- [P7-828 — Record shape and optional-field joins](docs/P7-828.md)
- [P7-830 — Function branch joins with variance](docs/P7-830.md)
- [P7-831 — Type-join invariant matrix](docs/P7-831.md)
- [P7-829 — Optional field access after record joins](docs/P7-829.md)
- [P7-832 — Generic variable identity in branch joins](docs/P7-832.md)
- [P7-833 — Function parameter-domain intersection with Any](docs/P7-833.md)
- [P7-834 — Nullable joins for generic type variables](docs/P7-834.md)
- [P7-835 — Nested structural paths in generic constraint conflicts](docs/P7-835.md)
- [P7-836 — Nested upper-bound mismatch diagnostics](docs/P7-836.md)
- [P7-837 — Nested generic variable identity](docs/P7-837.md)
- [P7-838 — Preserve unresolved variables during nested substitution](docs/P7-838.md)

- [P7-850 — Direct member dependent snapshots](docs/P7-850.md)
- [P7-851 — Forward/reverse dependency adjacency consistency](docs/P7-851.md)
- [P7-852 — Precise dependency edge diffs](docs/P7-852.md)
- [P7-853 — Diff-driven SCC invalidation schedule](docs/P7-853.md)
- [P7-854 — Dependency scheduling and diff hot-path optimization](docs/P7-854.md)
- [P7-855 — Session evaluation lifecycle observability](docs/P7-855.md)
- [P7-856 — Incremental cache retention diagnostics](docs/P7-856.md)
- [P7-857 — Environment-aware cache inheritance diagnostics](docs/P7-857.md)
- [P7-858 — Bounded multi-version member cache inheritance](docs/P7-858.md)
- [P7-859 — Multi-ancestor cache merging and footprint metrics](docs/P7-859.md)

- [P8-205 — Explicit-close error propagation through a composed table pipeline](docs/P8-205.md)

- [P8-206 — Preserve read and cleanup failures through a table pipeline](docs/P8-206.md)

- [P8-207 — Preserve dual failures in local streaming Group](docs/P8-207.md)

- [P8-208 — Retain nested ExpandTableColumn cleanup failures](docs/P8-208.md)

- [P8-209 — Join build/probe cleanup error aggregation](docs/P8-209.md)

- [P8-210 — Join build cancellation and cleanup retry](docs/P8-210.md)

- [P8-211 — Preserve probe row across cancellation](docs/P8-211.md)

- [P8-212 — Repeated Join cancellation checkpoints](docs/P8-212.md)

- [P8-213 — Outer Join unmatched-row cancellation recovery](docs/P8-213.md)

- [P8-214 — Full Outer Join match-state publication](docs/P8-214.md)

- [P8-226 — Empty Table.Sort criteria](docs/P8-226.md)
- [P8-227 — Table.Sort argument arity](docs/P8-227.md)
- [P8-228 — Table.Sort regression reconciliation](docs/P8-228.md)
- [P8-229 — List.Sort criteria coverage](docs/P8-229.md)
- [P8-230 — List.Sort callback cancellation](docs/P8-230.md)
- [P8-231 — Shared List and Table sort ordering](docs/P8-231.md)
- [P8-232 — Public Value.Compare API](docs/P8-232.md)
- [P8-233 — Value.Compare ordering laws](docs/P8-233.md)
- [P8-234 — List.Sort and Table.Sort ordering conformance](docs/P8-234.md)
- [P8-235 — Unified three-way comparer validation](docs/P8-235.md)
- [P8-236 — Sort comparer cancellation and stability](docs/P8-236.md)

- [P9-32 — Generic evidence propagation and constraint-set algebra](docs/P9-32.md)

- [P9-33 — Public generic function signature inference API](docs/P9-33.md)

- [P9-34 — Generic invocation conformance for named and bound callbacks](docs/P9-34.md)

- [P9-35 — Generic standard-library signatures for List and Table](docs/P9-35.md)

- [P9-36 — Immutable Table schema transformations](docs/P9-36.md)

- [P9-37 — Source-level Table schema inference](docs/P9-37.md)

- [P9-38 — Expanded Table schema inference](docs/P9-38.md)

- [P9-39 — Nested table column expansion](docs/P9-39.md)

- P9-39 also recognizes common M type constants (for example `Int64.Type` and `Text.Type`) in static column type transformations.

- [P9-40 — Table join schema inference](docs/P9-40.md)

- [P9-41 — Table.Combine and Table.Group schema inference](docs/P9-41.md)

- [P9-60 — Runtime signature contract checks](docs/P9-60.md)

- [P9-74 — Collection signature graph validation and parameter-order correction](docs/P9-74.md)

- [P9-75 — Table.AddIndexColumn and Table.NestedJoin signature alignment](docs/P9-75.md)

- [P9-76 — Additional List and Table signature drift corrections](docs/P9-76.md)

- [P9-79 — Preserve incremental evaluation in List.Distinct](docs/P9-77.md)
- [P9-80 — Nested type reflection round-trip coverage](docs/P9-80.md)
- [P9-81 — Cycle-safe semantic type graph cloning](docs/P9-81.md)
- [P9-83 — Unify semantic type graph cloning](docs/P9-83.md)
- [P9-107 — Align semantic function equality with optional parameter domains](docs/P9-107.md)
- [P9-108 — Unify public type equality and optional function parameter domains](docs/P9-108.md)
- [P9-109 — Align recursive type equality with fingerprint identity](docs/P9-109.md)
- [P9-110 — Verify type identity and generic cache key parity](docs/P9-110.md)
- [P9-111 — Harden structural equality against malformed type kinds](docs/P9-111.md)
- [P9-112 — Make type fingerprint traversal stack-safe](docs/P9-112.md)

- [P9-84 — Defer List.Distinct resource charges until demand](docs/P9-84.md)


- [P9-85 — Verify List.Distinct laziness through M source execution](docs/P9-85.md)

- [P9-86 — Preserve demand-driven evaluation for ordinary List.Union inputs](docs/P9-86.md)

- [P9-87 — Defer Intersect and Difference outer-input evaluation](docs/P9-87.md)

- [P9-88 — Resumable set-membership preparation](docs/P9-88.md)

- [P9-89 — Set-operation empty and singleton edge cases](docs/P9-89.md)

- [P9-90 — Resume structural duplicate comparisons](docs/P9-90.md)

- [P9-91 — Complete structural equality recovery in set output](docs/P9-91.md)

- [P9-92 — Public M expression coverage for composite set values](docs/P9-92.md)

- [P9-93 — Multi-input and mixed-value set semantics](docs/P9-93.md)

- [P9-94 — Membership index work counters](docs/P9-94.md)

- [P9-95 — Composite lookup scaling benchmark](docs/P9-95.md)

- [P9-96 — Composite lookup position and miss characterization](docs/P9-96.md)

- [P9-97 — Eager composite fingerprints for set membership](docs/P9-97.md)

- [P9-98 — Fingerprint/equality conformance and benchmark instrumentation](docs/P9-98.md)

- [P9-99 — Isolate lazy composite fallback and reuse fingerprints](docs/P9-99.md)
- [P9-100 — Reduce eager fingerprint allocation overhead](docs/P9-100.md)
- [P9-101 — Canonical Record fingerprints and equality conformance](docs/P9-101.md)
- [P9-102 — Record fingerprint ordering and allocation coverage](docs/P9-102.md)
- [P9-103 — Unordered Record structural equality](docs/P9-103.md)
- [P9-104 — Lazy Record equality and annotation boundaries](docs/P9-104.md)
- [P9-105 — EmbeddedDocument and annotation equality boundaries](docs/P9-105.md)
- [P9-106 — Structural equality for Table values](docs/P9-106.md)

- [P9-161 — End-to-end generic callback inference](docs/P9-161.md)

- [P9-162 — Nested structural generic callback results](docs/P9-162.md)

- [P9-163 — Multi-argument generic evidence merging](docs/P9-163.md)

- [P9-164 — Open and closed Record generic contracts](docs/P9-164.md)

- [P9-165 — Optional Record generic evidence](docs/P9-165.md)
- [P9-166 — Nested Record/List constraint propagation](docs/P9-166.md)

- [P9-167 — Runtime NativeFunction generic instantiation](docs/P9-167.md)

- [P9-168 — Automatic generic NativeFunction specialization](docs/P9-168.md)


- [P9-169 — Lazy NativeFunction generic specialization](docs/P9-169.md)

- [P9-170 — Static type metadata on lazy invocation thunks](docs/P9-170.md)

- [P9-171 — Shared callable generic specialization](docs/P9-171.md)

- [P9-172 — Explicit generic type-variable syntax](docs/P9-172.md)

- [P9-173 — Structural evidence for explicit generic type variables](docs/P9-173.md)
- [P9-174 — Generic type-variable binding isolation](docs/P9-174.md)

- [P9-175 — Explicit generic binders and bounded instantiation](docs/P9-175.md)

- [P9-176 — Dependent generic bounds](docs/P9-176.md)

- [P9-177 — Nested dependent generic bounds](docs/P9-177.md)
\n- [P9-178 — Cyclic generic constraint propagation](docs/P9-178.md)\n\n- [P9-179 — Deterministic generic constraint graph snapshots](docs/P9-179.md)\n\nP9-179 follow-up: graph snapshots now include sorted bound evidence and provenance paths, with insertion-order and large-chain regression coverage. See [P9-179](docs/P9-179.md).\n\n- [P9-180 — Unified variance-aware generic instantiation](docs/P9-180.md)\n

- [P9-190 — Nested structural mismatch diagnostics](docs/P9-190.md)


- [P9-191 — Deterministic structural diagnostics](docs/P9-191.md)


- [P9-192 — Structured generic diagnostics](docs/P9-192.md)

- [P9-193 — Generic constraint evidence chains](docs/P9-193.md)

- [P9-194 — Unified generic diagnostic envelope](docs/P9-194.md)

- [P9-195 — Source locations and related information](docs/P9-195.md)

- [P9-196 — AST source-span bridge](docs/P9-196.md)

- [P9-197 — Generic declaration location propagation](docs/P9-197.md)

- [P9-198 — Invocation argument source evidence](docs/P9-198.md)

- [P9-199 — Canonical invocation binding for generic source evidence](docs/P9-199.md)


- [P10-159 — Ownership-aware host function lifecycle](docs/P10-159.md)


- [P10-160 — Generation-fenced HostExecutor replacement](docs/P10-160.md)

- [P10-161 — Cancellable executor replacement and lifecycle snapshots](docs/P10-161.md)

- [P10-162 — Context-aware graceful HostRegistry shutdown](docs/P10-162.md)

- [P10-163 — Per-generation host execution metrics](docs/P10-163.md)

- [P10-164 — Bounded metrics history retention](docs/P10-164.md)


- [P10-200 — Concurrent cleanup retry coordination](docs/P10-200.md)


- [P10-201 — Context-aware serialization of ResourcePool.Close](docs/P10-201.md)


- [P10-202 — Close/factory publication race](docs/P10-202.md)


- [P10-203 — Resource lifecycle invariant validation](docs/P10-203.md)


- [P10-204 — Strict terminal resource lifecycle validation](docs/P10-204.md)


- [P10-205 — Explicit resource lifecycle snapshots](docs/P10-205.md)


- [P10-206 — Bounded resource lifecycle event history](docs/P10-206.md)


- [P10-207 — Manager-wide failed cleanup recovery](docs/P10-207.md)

 
- [P10-208 — Bounded resource recovery scheduler](docs/P10-208.md)


- [P10-209 — Persisted resource recovery task lifecycle](docs/P10-209.md)


- [P10-210 — File-backed recovery task store](docs/P10-210.md)


- [P10-211 — Recovery task leases and execution timeouts](docs/P10-211.md)


- [P10-220 — Atomic replay-to-live task event handoff](docs/P10-220.md)


- [P10-221 — Durable event consumer checkpoints and resume sessions](docs/P10-221.md)

- [P10-222 — Consumer Group leases and fencing generations](docs/P10-222.md)

- [P10-223 — Automatic consumer lease heartbeat sessions](docs/P10-223.md)

- [P10-224 — Consumer lease wait and failover acquisition](docs/P10-224.md)

- [P10-225 — Consumer Group lifecycle manager](docs/P10-225.md)

- [P10-226 — Atomic lease-fenced checkpoints](docs/P10-226.md)

- [P10-227 — Cooperative task assignment planner](docs/P10-227.md)

- [P10-228 — Consumer crash recovery and overflow safety](docs/P10-228.md)

- [P10-229 — Stop replay delivery after consumer close](docs/P10-229.md)

- [P10-230 — Cooperative revoke-before-grant handoff](docs/P10-230.md)

- [P10-231 — Versioned durable consumer group state](docs/P10-231.md)

- [P10-232 — Durable cooperative rebalance coordinator](docs/P10-232.md)

- [P10-233 — Assignment/member/lease ownership fencing](docs/P10-233.md)

- [P10-234 — Atomic in-process fenced task effects](docs/P10-234.md)

- [P10-235 — Fence activation integrated with durable rebalance commit](docs/P10-235.md)

- [P10-236 — Durable file-backed fencing authority](docs/P10-236.md)

- [P10-237 — Cross-process fenced file CAS](docs/P10-237.md)

- [P10-238 — Unified durable consumer coordination transaction store](docs/P10-238.md)
- [P10-252 — Persist lease generations during atomic recovery handoff](docs/P10-252.md)
- [P10-253 — Concurrent expired-lease takeover fencing](docs/P10-253.md)
- [P10-254 — Deterministic handoff time boundary](docs/P10-254.md)
- [P10-255 — Cross-instance file-store CAS fencing](docs/P10-255.md)
- [P10-256 — File-lock cancellation and deadlines](docs/P10-256.md)
- [P10-257 — Scoped abandoned temporary-file recovery](docs/P10-257.md)

- [P10-258 — Snapshot durability and literal-path recovery](docs/P10-258.md)

- [P10-259 — Injectable file persistence failures](docs/P10-259.md)

- [P10-260 — Short-write rejection in durable snapshots](docs/P10-260.md)

- [P10-261 — Reconcile ambiguous atomic replacement outcomes](docs/P10-261.md)


- [P10-282 — State-indexed Outbox batch claim selection](docs/P10-282.md)

- [P10-283 — Indexed Outbox batch ID resolution](docs/P10-283.md)

- [P10-284 — Incremental Outbox state-index maintenance](docs/P10-284.md)

- [P10-285 — Outbox index property and lease-fencing tests](docs/P10-285.md)

- [P10-286 — Outbox batch lookup and index benchmarks](docs/P10-286.md)

- [P10-287 — Batched Outbox state-index transitions](docs/P10-287.md)

- [P10-288 — File coordination store startup recovery I/O](docs/P10-288.md)

- [P10-289 — Million-record Outbox scale coverage](docs/P10-289.md)

- [P10-290 — File snapshot copy reduction](docs/P10-290.md)

- [P10-291 — Snapshot serialization baseline](docs/P10-291.md)

- [P10-292 — Versioned WAL frame codec prototype](docs/P10-292.md)

- [P10-293 — Single-process WAL file append and tail recovery](docs/P10-293.md)
- [P10-303 — Linear-time WAL segment retention proof lookup](docs/P10-303.md)
- [P10-304 — Append-only WAL manifest history](docs/P10-304.md)
- [P10-305 — Active WAL identity fencing during rotation](docs/P10-305.md)
- [P10-306 — File WAL rotation coordinator](docs/P10-306.md)
- [P10-307 — Read-only WAL crash reconciliation](docs/P10-307.md)
- [P10-308 — Durable WAL rotation intent journal](docs/P10-308.md)
- [P10-309 — Interrupted WAL rotation recovery](docs/P10-309.md)
- [P10-310 — Fenced WAL rotation intent retirement](docs/P10-310.md)
- [P10-311 — WAL rotation crash-recovery matrix](docs/P10-311.md)
- [P10-312 — WAL recovery restart and concurrency verification](docs/P10-312.md)
- [P10-373 — Linear-time WAL retention effect verification](docs/P10-373.md)
- [P10-374 — Restart after Anchor durability and before WAL unlink](docs/P10-374.md)
- [P10-375 — Restart after partial WAL segment unlink](docs/P10-375.md)
- [P10-376 — Linear-time anchored retention proof lookup](docs/P10-376.md)
- [P10-377 — Retention proof from an anchored WAL suffix](docs/P10-377.md)
- [P10-378 — Two file-backed WAL retention rounds across restarts](docs/P10-378.md)
- [P10-379 — Deterministic WAL unlink and directory-sync failure recovery](docs/P10-379.md)
- [P10-380 — WAL retention Anchor atomic-publication failures and Prepared recovery](docs/P10-380.md)
- [P10-381 — File WAL writer sequence continuity across rotations](docs/P10-381.md)
- [P10-382 — Replay durable WAL frames after a coordination restart](docs/P10-382.md)

- [P10-383 — Stable WAL replay identity across restart](docs/P10-383.md)

- [P10-384 — WAL replay ownership epoch fencing across handoff](docs/P10-384.md)

- [P10-385 — Idempotent recovery after a lost WAL checkpoint acknowledgement](docs/P10-385.md)

- [P10-386 — Bidirectional WAL and coordination consistency audit](docs/P10-386.md)

- [P10-387 — Persisted WAL stream identity](docs/P10-387.md)

- [P10-388 — Canonical WAL stream identity validation](docs/P10-388.md)

- [P10-389 — Durable WAL stream lifecycle registry](docs/P10-389.md)

- [P10-390 — Immutable WAL file-instance binding](docs/P10-390.md)

- [P10-391 — Checkpoint and retention-anchor file identity closure](docs/P10-391.md)

- [P10-392 — Exact Manifest binding for WAL rotation intents](docs/P10-392.md)

- [P10-393 — Monotonic WAL rotation intent timestamps](docs/P10-393.md)

- [P10-394 — Clock-rollback-safe WAL rotation recovery timestamps](docs/P10-394.md)

- [P10-395 — Reject same-generation source Manifest rewrites during WAL recovery](docs/P10-395.md)

- [P10-396 — Preserve monotonic intent timestamps through recovery](docs/P10-396.md)
- [P10-397 — Centralized WAL file-descriptor identity verification](docs/P10-397.md)
- [P10-398 — Safe classification of orphan and temporary WAL artifacts](docs/P10-398.md)
- [P10-399 — Unified WAL lifecycle fencing for intent retirement](docs/P10-399.md)

- [P10-512 — List suffix cancellation publication boundaries](docs/P10-512.md)
- [P10-513 — Predicate Skip retry and boundary correctness](docs/P10-513.md)
- [P10-514 — List iterator context normalization and Skip retry](docs/P10-514.md)
- [P10-515 — Streaming slice adapter cancellation regression coverage](docs/P10-515.md)
- [P10-516 — List slice differential and iterator lifecycle tests](docs/P10-516.md)
- [P10-517 — Dynamic List.Range boundary semantics](docs/P10-517.md)
- [P10-518 — Shared Generator cache and iterator budget isolation](docs/P10-518.md)

- [P10-519 — Concurrent shared List iterator production](docs/P10-519.md)

- [P10-520 — Cancellation isolation for shared List production](docs/P10-520.md)

- [P10-521 — Cancellation isolation for waiting List consumers](docs/P10-521.md)

- [P10-522 — List Generator terminal lifecycle and retry semantics](docs/P10-522.md)

- [P10-523 — List Generator producer handoff after cancellation](docs/P10-523.md)

- [P10-524 — Concurrent Generator index ordering and terminal publication](docs/P10-524.md)

- [P10-525 — Prevent late publication by canceled List producers](docs/P10-525.md)

- [P10-526 — Concurrent fused List.Transform consumers](docs/P10-526.md)

- [P10-527 — Evaluation budget isolation across fused transform consumers](docs/P10-527.md)

- [P10-528 — Deep-stage retry and consumer budget isolation](docs/P10-528.md)

- [P10-529 — Permanent deep-stage failure in fused List.Transform](docs/P10-529.md)

- [P10-530 — Concurrent publication of terminal List.Transform failures](docs/P10-530.md)

- [P10-531 — Concurrent EOF publication for fused List.Transform](docs/P10-531.md)

- [P10-532 — Close list cursors on materialization exits](docs/P10-532.md)

- [P10-533 — Release ListIterator references at EOF](docs/P10-533.md)

- [P10-534 — Preserve published list prefix after terminal failure](docs/P10-534.md)

- [P10-535 — Centralize List Generator lifecycle states](docs/P10-535.md)

- [P10-536 — Centralize List Generator production transitions](docs/P10-536.md)

- [P10-546 — Implement streaming List.Accumulate](docs/P10-546.md)
- [P10-547 — List.MatchesAll and List.MatchesAny](docs/P10-547.md)
- [P10-548 — List.ContainsAll and List.ContainsAny](docs/P10-548.md)
- [P10-549 — Standard-library registration syntax repair](docs/P10-549.md)
- [P10-550 — Final duplicate separator cleanup](docs/P10-550.md)
- [P10-551 — List membership equation criteria](docs/P10-551.md)

- [P10-2047 — Equality cleanup across nested frames](docs/P10-2047.md)

- [P10-2048 — Abandon canceled nested Table equality safely](docs/P10-2048.md)

- [P10-2049 — Nested List/Table equality abandonment](docs/P10-2049.md)

- [P10-2050 — Generated List/Table equality abandonment](docs/P10-2050.md)

- [P10-2051 — Mixed nested equality cleanup matrix](docs/P10-2051.md)

- [P10-2052 — Nested Generator/Equality recovery](docs/P10-2052.md)
- [P10-2053 — Equality cleanup panic containment and retry ownership](docs/P10-2053.md)
- [P10-2054 — Preserve equality read and dual-cleanup failures](docs/P10-2054.md)
- [P10-2055 — Generated List → Table equality resume chain](docs/P10-2055.md)
