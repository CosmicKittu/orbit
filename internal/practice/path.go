package practice

// path is a short route through the common interview patterns, easiest first
// within each. It only holds names and links; the problems are on LeetCode.
var path = []Suggested{
	{"two-sum", "Two Sum", "easy", "Hash map"},
	{"contains-duplicate", "Contains Duplicate", "easy", "Hash map"},
	{"valid-anagram", "Valid Anagram", "easy", "Hash map"},
	{"valid-palindrome", "Valid Palindrome", "easy", "Two pointers"},
	{"best-time-to-buy-and-sell-stock", "Best Time to Buy and Sell Stock", "easy", "Sliding window"},
	{"valid-parentheses", "Valid Parentheses", "easy", "Stack"},
	{"binary-search", "Binary Search", "easy", "Binary search"},
	{"reverse-linked-list", "Reverse Linked List", "easy", "Linked list"},
	{"merge-two-sorted-lists", "Merge Two Sorted Lists", "easy", "Linked list"},
	{"linked-list-cycle", "Linked List Cycle", "easy", "Linked list"},
	{"invert-binary-tree", "Invert Binary Tree", "easy", "Trees"},
	{"maximum-depth-of-binary-tree", "Maximum Depth of Binary Tree", "easy", "Trees"},
	{"same-tree", "Same Tree", "easy", "Trees"},
	{"climbing-stairs", "Climbing Stairs", "easy", "Dynamic programming"},
	{"group-anagrams", "Group Anagrams", "medium", "Hash map"},
	{"top-k-frequent-elements", "Top K Frequent Elements", "medium", "Heap"},
	{"product-of-array-except-self", "Product of Array Except Self", "medium", "Arrays"},
	{"longest-consecutive-sequence", "Longest Consecutive Sequence", "medium", "Hash map"},
	{"3sum", "3Sum", "medium", "Two pointers"},
	{"container-with-most-water", "Container With Most Water", "medium", "Two pointers"},
	{"longest-substring-without-repeating-characters", "Longest Substring Without Repeating Characters", "medium", "Sliding window"},
	{"daily-temperatures", "Daily Temperatures", "medium", "Stack"},
	{"search-in-rotated-sorted-array", "Search in Rotated Sorted Array", "medium", "Binary search"},
	{"find-minimum-in-rotated-sorted-array", "Find Minimum in Rotated Sorted Array", "medium", "Binary search"},
	{"remove-nth-node-from-end-of-list", "Remove Nth Node From End of List", "medium", "Linked list"},
	{"reorder-list", "Reorder List", "medium", "Linked list"},
	{"binary-tree-level-order-traversal", "Binary Tree Level Order Traversal", "medium", "Trees"},
	{"validate-binary-search-tree", "Validate Binary Search Tree", "medium", "Trees"},
	{"kth-smallest-element-in-a-bst", "Kth Smallest Element in a BST", "medium", "Trees"},
	{"lowest-common-ancestor-of-a-binary-search-tree", "Lowest Common Ancestor of a Binary Search Tree", "medium", "Trees"},
	{"kth-largest-element-in-an-array", "Kth Largest Element in an Array", "medium", "Heap"},
	{"combination-sum", "Combination Sum", "medium", "Backtracking"},
	{"subsets", "Subsets", "medium", "Backtracking"},
	{"word-search", "Word Search", "medium", "Backtracking"},
	{"implement-trie-prefix-tree", "Implement Trie (Prefix Tree)", "medium", "Trie"},
	{"number-of-islands", "Number of Islands", "medium", "Graphs"},
	{"clone-graph", "Clone Graph", "medium", "Graphs"},
	{"course-schedule", "Course Schedule", "medium", "Graphs"},
	{"rotting-oranges", "Rotting Oranges", "medium", "Graphs"},
	{"house-robber", "House Robber", "medium", "Dynamic programming"},
	{"coin-change", "Coin Change", "medium", "Dynamic programming"},
	{"longest-increasing-subsequence", "Longest Increasing Subsequence", "medium", "Dynamic programming"},
	{"unique-paths", "Unique Paths", "medium", "Dynamic programming"},
	{"word-break", "Word Break", "medium", "Dynamic programming"},
	{"jump-game", "Jump Game", "medium", "Greedy"},
	{"maximum-subarray", "Maximum Subarray", "medium", "Greedy"},
	{"merge-intervals", "Merge Intervals", "medium", "Intervals"},
	{"insert-interval", "Insert Interval", "medium", "Intervals"},
	{"rotate-image", "Rotate Image", "medium", "Matrix"},
	{"set-matrix-zeroes", "Set Matrix Zeroes", "medium", "Matrix"},
	{"minimum-window-substring", "Minimum Window Substring", "hard", "Sliding window"},
	{"trapping-rain-water", "Trapping Rain Water", "hard", "Two pointers"},
	{"merge-k-sorted-lists", "Merge k Sorted Lists", "hard", "Heap"},
	{"binary-tree-maximum-path-sum", "Binary Tree Maximum Path Sum", "hard", "Trees"},
}

var bySlug = func() map[string]Suggested {
	m := map[string]Suggested{}
	for _, p := range path {
		m[p.Slug] = p
	}
	return m
}()
