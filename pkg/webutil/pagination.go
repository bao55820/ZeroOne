package webutil

// BuildPageNumbers 生成分页序列，0 表示省略号
func BuildPageNumbers(current, total, window int) []int {
	if total <= 0 {
		return nil
	}
	nums := make([]int, 0, window*2+1)
	for i := 1; i <= total; i++ {
		if i == 1 || i == total || (i >= current-window && i <= current+window) {
			nums = append(nums, i)
		} else if len(nums) > 0 && nums[len(nums)-1] != 0 {
			nums = append(nums, 0) // 省略号
		}
	}
	return nums
}
