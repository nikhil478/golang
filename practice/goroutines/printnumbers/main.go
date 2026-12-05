package main

import (
	"fmt"
	"sync"
)

// func main() {

// 	// wg := sync.WaitGroup{}
// 	// wg.Go(func() {
// 	// 	fmt.Printf("Hello World! \n")
// 	// })
// 	// wg.Wait()

// 	// // write a program to print  1 2 3 4 5 6 7 8 9 10 using go routine

// 	// wg := sync.WaitGroup{}
// 	// oddCh := make(chan struct{})
// 	// evenCh := make(chan struct{})

// 	// wg.Go(func() {
// 	// 	printOddNumbers(oddCh, evenCh)
// 	// })

// 	// wg.Go(func() {
// 	// 	printEvenNumbers(oddCh, evenCh)
// 	// })

// 	// oddCh <- struct{}{}
// 	// wg.Wait()

// 	// // NOTE : here we have buffered channel thats why it works if we had unbuffered then this will block the go routine for the edge cases
// 	// // 	oddCh := make(chan int, 1)
// 	// // evenCh := make(chan int, 1)

// 	//

// 	// wg := sync.WaitGroup{}

// 	// firstCh := make(chan struct{})
// 	// secondCh := make(chan struct{})
// 	// thirdCh := make(chan struct{})

// 	// wg.Go(func() {
// 	// 	printFirstIndex(secondCh, firstCh)
// 	// })

// 	// wg.Go(func() {
// 	// 	printSecIndex(thirdCh, secondCh)
// 	// })

// 	// wg.Go(func() {
// 	// 	printThirdIndex(firstCh, thirdCh)
// 	// })

// 	// firstCh <- struct{}{}
// 	// wg.Wait()

// 	// generalized version
// 	// wg := sync.WaitGroup{}

// 	// channels := make([]chan struct{}, 3, 3)

// 	// for idx := range channels {
// 	// 	channels[idx] = make(chan struct{})
// 	// }

// 	// for curr := 0; curr < 3; curr++ {
// 	// 	next := (curr + 1) % 3
// 	// 	wg.Go(func() {
// 	// 		writeNumbers(curr+1, channels[next], channels[curr])
// 	// 	})
// 	// }

// 	// channels[0] <- struct{}{}

// 	// wg.Wait()

// }

// // func printOddNumbers(oddCh <-chan struct{}, evenCh chan<- struct{}) {

// // 	for i := 1; i <= 1000; i += 2 {
// // 		<-oddCh
// // 		fmt.Printf("Value of i : %d \n", i)
// // 		evenCh <- struct{}{}
// // 	}

// // }

// // func printEvenNumbers(oddCh chan<- struct{}, evenCh <-chan struct{}) {

// // 	for i := 2; i <= 1000; i += 2 {
// // 		<-evenCh
// // 		fmt.Printf("Value of i : %d \n", i)
// // 		if i < 1000 {
// // 			oddCh <- struct{}{}
// // 		}
// // 	}

// // }

// // func printFirstIndex(ch2 chan <- struct{}, ch1 <- chan struct{}) {
// // 	for i := 1; i <= 1000; i += 3 {
// // 		<-ch1
// // 		fmt.Printf("Value of i : %d \n", i)
// // 		if i < 1000 {
// // 			ch2 <- struct{}{}
// // 		}
// // 	}
// // }

// // func printSecIndex(ch3 chan <- struct{}, ch2 <- chan struct{}) {
// // 	for i := 2; i <= 1000; i += 3 {
// // 		<- ch2
// // 		fmt.Printf("Value of i : %d \n", i)
// // 		if i < 1000 {
// // 			ch3 <- struct{}{}
// // 		}
// // 	}
// // }

// // func printThirdIndex(ch1 chan <- struct{}, ch3<- chan struct{}) {
// // 	for i := 3; i <= 1000; i += 3 {
// // 		<- ch3
// // 		fmt.Printf("Value of i : %d \n", i)
// // 		if i < 1000 {
// // 			ch1 <- struct{}{}
// // 		}
// // 	}
// // }

func writeNumbers(G int, send chan<- struct{}, receive <-chan struct{}) {
	for i := 0; i <= 1000; i += 3 {
		<-receive
		fmt.Printf("G : %d val : %d \n", G, i)
		if i < 999 || G < 2 {
			send <- struct{}{}
		}
	}
}

func main() {
	wg := sync.WaitGroup{}
	channels := make([]chan struct{}, 3, 3)

	for idx := range channels {
		channels[idx] = make(chan struct{})
	}

	for i := 0; i < 3; i++ {
		next := (i + 1) % 3
		wg.Go(func() {
			writeNumbers(i, channels[next], channels[i])
		})
	}

	channels[0] <- struct{}{}
	wg.Wait()
}
